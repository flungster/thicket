package page

// Unit tests for the meta-read helpers (R2-F09): snippets must stay valid
// UTF-8 and contain the title even when case folding changes byte lengths
// or the pad window lands mid-rune.

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLinkSnippetStaysValidUTF8(t *testing.T) {
	// "İ" lowercases to two code points, so a ToLower-based index drifts
	// ahead of the original string; the prefix is long enough to push the
	// window off by more than one rune. Multi-byte runes fill both sides
	// so the ±snippetPad window cuts mid-rune.
	prefix := strings.Repeat("İé ", 30)
	suffix := strings.Repeat("ü ö ä ", 30)
	content := prefix + "Ünïcodé Tëst and İstanbul and more " + suffix

	for _, title := range []string{"İstanbul", "Ünïcodé Tëst", "and"} {
		snip := linkSnippet(content, title)
		if snip == "" {
			t.Fatalf("no snippet for %q", title)
		}
		if !utf8.ValidString(snip) {
			t.Fatalf("snippet for %q is not valid UTF-8: %q", title, snip)
		}
		if !strings.Contains(snip, title) {
			t.Fatalf("snippet for %q lost the title: %q", title, snip)
		}
	}
}

func TestLinkSnippetFoldsCase(t *testing.T) {
	snip := linkSnippet("The Quokkas are round", "quokkas")
	if snip == "" {
		t.Fatal("no snippet for the folded title")
	}
	if !strings.Contains(snip, "Quokkas") {
		t.Fatalf("folded snippet lost the content spelling: %q", snip)
	}
}

func TestLinkSnippetNoMatch(t *testing.T) {
	if snip := linkSnippet("plain content", "absent"); snip != "" {
		t.Fatalf("want no snippet, got %q", snip)
	}
}
