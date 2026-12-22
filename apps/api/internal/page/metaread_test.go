package page

// Unit tests for the meta-read helpers: snippets must stay valid
// UTF-8 and contain the title even when case folding changes byte lengths
// or the pad window lands mid-rune.

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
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

func TestDecodeTagCursor(t *testing.T) {
	// A corrupt base64url cursor must satisfy the sentinel the handler maps
	// to 400 *and* keep the underlying decode error, so the reason is not
	// lost (standards §5: context first, %w last).
	if _, err := decodeTagCursor("!!!"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("corrupt base64: want ErrInvalidCursor, got %v", err)
	} else if !errors.As(err, new(base64.CorruptInputError)) {
		t.Fatalf("corrupt base64: want the decode error wrapped, got %v", err)
	}

	notAUuid := base64.RawURLEncoding.EncodeToString([]byte("not-a-uuid"))
	id, err := decodeTagCursor(notAUuid)
	if !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("bad uuid: want ErrInvalidCursor, got %v", err)
	}
	if !strings.Contains(err.Error(), "invalid UUID") {
		t.Fatalf("bad uuid: want the parse error wrapped, got %v", err)
	}
	if id != uuid.Nil {
		t.Fatalf("bad uuid: want uuid.Nil, got %v", id)
	}

	want := uuid.New()
	got, err := decodeTagCursor(encodeTagCursor(want))
	if err != nil {
		t.Fatalf("round trip: want no error, got %v", err)
	}
	if got != want {
		t.Fatalf("round trip: want %v, got %v", want, got)
	}
}
