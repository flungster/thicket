package frontmatter

import (
	"strings"
	"testing"
)

func TestPatchTextKeepsCommentsOfUntouchedKeys(t *testing.T) {
	// The text fallback removes whole key blocks; blank and comment lines
	// between blocks document the key that follows and must survive (MD§2:
	// untouched lines stay byte-identical).
	fm := "status: draft\n\n# describes tags\ntags: [a, b]\n# describes icon\nicon: cat\n"
	got, err := patchText(fm, map[string]any{}, []string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# describes tags", "tags: [a, b]", "# describes icon", "icon: cat"} {
		if !strings.Contains(got, want) {
			t.Errorf("patchText dropped %q, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "status") {
		t.Errorf("patchText kept the unset key, got:\n%s", got)
	}
}

func TestPatchTextDropsBlockValueAndItsComments(t *testing.T) {
	// Comments and continuations inside a removed block are the documented
	// trade-off and go with it; the next block still starts clean.
	fm := "meta:\n  nested: true\n  # inner note\nlist:\n  - one\n  - two\n# about tags\ntags: [x]\n"
	got, err := patchText(fm, map[string]any{}, []string{"meta", "list"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "# about tags\ntags: [x]\n" {
		t.Errorf("got:\n%s", got)
	}
}

// Text the encoder cannot round-trip (here: a blank line, or a column-0
// sequence) takes the fallback; setting an existing key must replace it
// (MD§2.2), not append a duplicate.
func TestPatchFallbackReplacesExistingKeys(t *testing.T) {
	cases := []struct{ name, fm, want string }{
		{"scalar", "status: draft\n\nicon: cat\n", "status: done\n\nicon: cat\n"},
		{"quoted key", "\"status\": draft\n\nicon: cat\n", "status: done\n\nicon: cat\n"},
		{"column-0 sequence", "status:\n- a\n- b\n# about icon\nicon: cat\n", "status: done\n# about icon\nicon: cat\n"},
		{"flow mapping", "{status: draft, icon: cat}", "{status: done, icon: cat}\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Patch(c.fm, map[string]any{"status": "done"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// JSON numbers arrive as float64; whole ones are written as integers, not in
// exponent notation, on both patch paths.
func TestPatchWritesWholeNumbersAsIntegers(t *testing.T) {
	set := map[string]any{"count": float64(1000000), "list": []any{float64(20000000)}}
	for _, fm := range []string{"a: 1\n", "a: 1\n\nb: 2\n"} {
		got, err := Patch(fm, set, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"count: 1000000\n", "- 20000000\n"} {
			if !strings.Contains(got, want) {
				t.Errorf("Patch(%q) = %q, want it to contain %q", fm, got, want)
			}
		}
	}
}

// Splitting keeps the newline before the closing fence, so a patched
// front-matter joins without gaining a blank line (markdown.md §2).
func TestSplitPatchJoinRoundTrip(t *testing.T) {
	file := "---\n# about a\na: 1\n# about b\nb: 2\n# the end\n---\nbody\n"
	fm, body := Split(file)
	if fm != "# about a\na: 1\n# about b\nb: 2\n# the end\n" {
		t.Fatalf("fm = %q", fm)
	}
	if got := Join(fm, body); got != file {
		t.Errorf("Join = %q, want %q", got, file)
	}
	for name, c := range map[string]struct {
		set   map[string]any
		unset []string
		want  string
	}{
		"replace":    {set: map[string]any{"a": "z"}, want: "# about a\na: z\n# about b\nb: 2\n# the end\n"},
		"add":        {set: map[string]any{"c": "d"}, want: "# about a\na: 1\n# about b\nb: 2\n# the end\nc: d\n"},
		"unset last": {unset: []string{"b"}, want: "# about a\na: 1\n# about b\n# the end\n"},
	} {
		got, err := Patch(fm, c.set, c.unset)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

// EditStrings changes only the entries edit changes. The unindented lists
// take Patch's text path, where a comment next to the list must be neither
// lost nor written twice.
func TestEditStrings(t *testing.T) {
	edit := func(s string) (string, bool) {
		switch s {
		case "old":
			return "new", true
		case "gone":
			return "", false
		}
		return s, true
	}
	for _, tc := range []struct{ name, in, want string }{
		{"no key", "a: 1\n", "a: 1\n"},
		{"empty", "", ""},
		{"nothing to change", "tags:   [ a,b ]\n", "tags:   [ a,b ]\n"},
		{"string", "tags: old\n", "tags: new\n"},
		{"string dropped", "a: 1\ntags: gone\n", "a: 1\n"},
		{"not a string", "tags: 5\n", "tags: 5\n"},
		{"last entry dropped", "tags: [gone]\n", ""},
		{"only a number left", "tags: [gone, 5]\n", "tags: [5]\n"},
		{"nested values stay", "tags:\n  - old\n  - k: old\n  - [old]\n", "tags:\n  - new\n  - k: old\n  - [old]\n"},
		{"line comment", "tags:\n  - old # why\n", "tags:\n  - new # why\n"},
		{"text path, comment after the list", "tags:\n- old\n- x\n# owner\nowner: me\n", "tags:\n  - new\n  - x\n# owner\nowner: me\n"},
		{"text path, blank line and comment", "tags:\n- old\n- x\n\n# owner\nowner: me\n", "tags:\n  - new\n  - x\n\n# owner\nowner: me\n"},
		{"text path, last key", "a:   1\ntags:\n- x\n- gone\n# end\n", "a:   1\ntags:\n  - x\n# end\n"},
		{"text path, comment in the list", "tags:\n- x\n# note\n- y\n- gone\n", "tags:\n  - x\n  # note\n  - y\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EditStrings(tc.in, "tags", edit)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
