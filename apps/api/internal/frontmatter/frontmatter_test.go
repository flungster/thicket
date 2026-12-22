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
