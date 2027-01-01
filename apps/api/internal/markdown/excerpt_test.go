package markdown

// Unit tests for Excerpt (specs/api.md §2.3, v1.2).

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExcerptPlainParagraph(t *testing.T) {
	assert.Equal(t,
		"Hello world, this is prose.",
		Excerpt("Hello world,\nthis is **prose**.", 160))
}

func TestExcerptSkipsCodeAndHTML(t *testing.T) {
	body := "Text before.\n\n```go\nfmt.Println(\"hidden\")\n```\n\n" +
		"<div class=\"x\">hidden html</div>\n\nText after."
	assert.Equal(t, "Text before. Text after.", Excerpt(body, 160))
}

func TestExcerptInlineCodeKeepsItsText(t *testing.T) {
	// An inline code span is inline text, not a code block: its content is
	// prose to the excerpt.
	assert.Equal(t, "Call fmt.Println now.", Excerpt("Call `fmt.Println` now.", 160))
}

func TestExcerptWikiLinkShowsDisplayTextNotID(t *testing.T) {
	body := "See [[Network notes|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]] for details."
	got := Excerpt(body, 160)
	assert.NotContains(t, got, "0193f6c2")
	assert.Equal(t, "See Network notes for details.", got)
}

func TestExcerptEmbedShowsNothing(t *testing.T) {
	assert.Equal(t, "Before only.",
		Excerpt("Before only. ![[Some page|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]]", 160))
}

func TestExcerptCollapsesAndCuts(t *testing.T) {
	body := "one   two\n\nthree four five"
	assert.Equal(t, "one two three four five", Excerpt(body, 160))

	long := ""
	for i := 0; i < 200; i++ {
		long += "é"
	}
	got := Excerpt(long, 160)
	assert.Len(t, []rune(got), 160)
	// A rune-boundary cut: no broken multi-byte rune at the end.
	assert.Equal(t, "\u00e9", string([]rune(got)[len([]rune(got))-1]))
}

func TestExcerptEmptyBody(t *testing.T) {
	assert.Equal(t, "", Excerpt("", 160))
	assert.Equal(t, "", Excerpt("```\ncode only\n```\n", 160))
}
