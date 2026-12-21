package markdown

// Unit tests for Extract; the corpus in testdata/markdown/links drives the
// renderer-facing cases end to end (corpus_test.go).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flungster/thicket/apps/api/internal/frontmatter"
)

func TestExtractWikiLinks(t *testing.T) {
	out := Extract("[[Plain]] [[Resolved|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]] "+
		"[[Alias target|display text]] [[a|b|c]]", nil)
	require.Len(t, out.Links, 4)
	assert.Equal(t, "Plain", out.Links[0].Title)
	assert.Nil(t, out.Links[0].TargetID)
	id, err := uuid.Parse("0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e")
	require.NoError(t, err)
	assert.Equal(t, &id, out.Links[1].TargetID)
	assert.Equal(t, "Resolved", out.Links[1].Title)
	// The Obsidian alias is display-only: the title stays the target.
	assert.Equal(t, "Alias target", out.Links[2].Title)
	assert.Nil(t, out.Links[2].TargetID)
	// More than one pipe: the first splits, the rest is not a UUID.
	assert.Equal(t, "a", out.Links[3].Title)
	assert.Nil(t, out.Links[3].TargetID)
}

func TestExtractEmbeds(t *testing.T) {
	out := Extract("![[Page|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]] ![[Missing]]", nil)
	require.Len(t, out.Links, 2)
	assert.Equal(t, "EMBED", string(out.Links[0].Kind))
	assert.Equal(t, "Page", out.Links[0].Title)
	assert.Equal(t, "EMBED", string(out.Links[1].Kind))
	assert.Nil(t, out.Links[1].TargetID)
}

func TestExtractThicketView(t *testing.T) {
	out := Extract("```thicket-view\ncollection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e\n"+
		"view: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b\n```\n", nil)
	require.Len(t, out.Links, 1)
	assert.Equal(t, "EMBED", string(out.Links[0].Kind))
	id, err := uuid.Parse("0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e")
	require.NoError(t, err)
	assert.Equal(t, &id, out.Links[0].TargetID)
	assert.Empty(t, out.Links[0].Title)
}

func TestExtractThicketViewWithoutCollection(t *testing.T) {
	out := Extract("```thicket-view\nview: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b\n```\n", nil)
	assert.Empty(t, out.Links)
}

func TestExtractNotLinks(t *testing.T) {
	// Each of these must produce no link: empty title, stray or nested
	// brackets, no closer, spanning lines, and ordinary markdown links.
	for _, body := range []string{
		"[[]] and [[   ]]",
		"[[a]b]] and [[[nested]]",
		"[[unclosed and [[a\nb]]",
		"[plain](link) and [ref][r]\n\n[r]: /x",
		"code `[[x]]`, fence:\n\n```\n[[x]]\n```\n\n    [[x]]",
		"\\[\\[escaped]]",
	} {
		assert.Empty(t, Extract(body, nil).Links, "body: %q", body)
	}
}

func TestExtractTags(t *testing.T) {
	out := Extract("body", map[string]any{"tags": []any{"reading", " Reading ", 42, nil, ""}})
	assert.Equal(t, []string{"reading"}, out.Tags)

	single := Extract("body", map[string]any{"tags": " travel "})
	assert.Equal(t, []string{"travel"}, single.Tags)

	assert.Nil(t, Extract("body", nil).Tags)
	assert.Nil(t, Extract("body", map[string]any{"tags": map[string]any{"a": 1}}).Tags)
}

// Names that fail the tags.name CHECK (^[^\s#,]{1,64}$, measured in runes)
// are skipped, not saved: the save must not 500 on a constraint violation
// (R2-F06).
func TestExtractTagsSkipsInvalidNames(t *testing.T) {
	long := strings.Repeat("x", 65)
	for _, tc := range []struct {
		name string
		tags []string
		want []string
	}{
		{"space", []string{"my tag"}, nil},
		{"hash prefix", []string{"#x", "ok"}, []string{"ok"}},
		{"comma", []string{"a,b"}, nil},
		{"too long", []string{long}, nil},
		{"64 runes ok", []string{strings.Repeat("é", 64)}, []string{strings.Repeat("é", 64)}},
		{"mixed", []string{"my tag", "ok", "#y", " also "}, []string{"ok", "also"}},
		// The class must cover every character Postgres's [[:space:]]
		// matches, plus U+0085 and the BOM; these all used to slip
		// through the filter and fail the CHECK (R2-F26).
		{"vertical tab", []string{"a\u000Bb"}, nil},
		{"next line", []string{"a\u0085b"}, nil},
		{"no-break space", []string{"a\u00A0b"}, nil},
		{"em space", []string{"a\u2003b"}, nil},
		{"line separator", []string{"a\u2028b"}, nil},
		{"BOM", []string{"a\uFEFFb"}, nil},
	} {
		names := make([]any, len(tc.tags))
		for i, n := range tc.tags {
			names[i] = n
		}
		out := Extract("body", map[string]any{"tags": names})
		assert.Equal(t, tc.want, out.Tags, tc.name)
	}
}

// corpusDir is testdata/markdown/links at the repository root.
func corpusDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "testdata", "markdown", "links")
	abs, err := filepath.Abs(dir)
	require.NoError(t, err)
	return abs
}

type corpusCase struct {
	Links []struct {
		Kind     string     `json:"kind"`
		TargetID *uuid.UUID `json:"targetId"`
		Title    string     `json:"title"`
	} `json:"links"`
	Tags []string `json:"tags"`
}

// TestCorpus runs every testdata/markdown/links/<name>.md through Extract:
// the file is a whole page (front-matter optional), and the expected links
// and tags live in <name>.expected.json.
func TestCorpus(t *testing.T) {
	entries, err := os.ReadDir(corpusDir(t))
	require.NoError(t, err)
	ran := 0
	for _, e := range entries {
		name := e.Name()
		if filepath.Ext(name) != ".md" {
			continue
		}
		ran++
		t.Run(name[:len(name)-3], func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(corpusDir(t), name))
			require.NoError(t, err)
			expectedRaw, err := os.ReadFile(filepath.Join(corpusDir(t), name[:len(name)-3]+".expected.json"))
			require.NoError(t, err, "missing .expected.json for %s", name)

			fm, body := frontmatter.Split(string(raw))
			properties, err := frontmatter.Parse(fm)
			require.NoError(t, err)
			out := Extract(body, properties)

			var want corpusCase
			require.NoError(t, json.Unmarshal(expectedRaw, &want))
			if len(want.Tags) == 0 {
				want.Tags = nil // JSON [] and absent both mean no tags
			}
			require.Len(t, out.Links, len(want.Links), name)
			for i, l := range out.Links {
				assert.Equal(t, want.Links[i].Kind, string(l.Kind), "%s link %d kind", name, i)
				assert.Equal(t, want.Links[i].TargetID, l.TargetID, "%s link %d targetId", name, i)
				assert.Equal(t, want.Links[i].Title, l.Title, "%s link %d title", name, i)
			}
			assert.Equal(t, want.Tags, out.Tags, name)
		})
	}
	assert.GreaterOrEqual(t, ran, 5, "corpus looks empty")
}
