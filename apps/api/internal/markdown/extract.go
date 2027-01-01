// Package markdown extracts the linking and tagging syntax of Thicket
// (specs/markdown.md §2.1, §3.1, §3.2, §3.5) from a page body: wiki links,
// embeds, collection-view fences and front-matter tags. It parses the body
// once with goldmark plus a small extension that turns that syntax into AST
// nodes, then walks the tree. Resolution of unresolved titles against pages
// is the save pipeline's job (M2-T03); this package only reads.
package markdown

import (
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// md parses with the Thicket extension; parsing has no side effects, so one
// parser instance is safe for concurrent use.
var md = goldmark.New(goldmark.WithExtensions(extender{}))

// Extracted is everything a page save records from one body: the links and
// embeds written in it, and the page's tags from its properties.
type Extracted struct {
	Links []Link
	Tags  []string
}

// Link is one wiki link or embed. TargetID is nil while the title is
// unresolved (specs/markdown.md §3.1); Title is the display text as written,
// never the Obsidian alias.
type Link struct {
	Kind     ref.LinkKind
	TargetID *uuid.UUID
	Title    string
}

// Extract parses body and reads the tags out of the page's parsed
// front-matter properties ("tags": a string or a list, specs/markdown.md
// §2.1). Links come back in document order, code spans and code blocks
// excluded.
func Extract(body string, properties map[string]any) Extracted {
	var out Extracted
	doc := md.Parser().Parse(text.NewReader([]byte(body)))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *WikiLink:
			if l, ok := toLink(node); ok {
				out.Links = append(out.Links, l)
			}
		case *ThicketView:
			if id, ok := viewCollection(node); ok {
				out.Links = append(out.Links, Link{Kind: ref.LinkKindEmbed, TargetID: &id})
			}
		}
		return ast.WalkContinue, nil
	})
	out.Tags = tags(properties)
	return out
}

// LinkOffsets returns where each wiki link and embed of body opens (the
// offset of its [[), so a rewrite can leave link syntax in code alone.
func LinkOffsets(body string) map[int]bool {
	out := map[int]bool{}
	doc := md.Parser().Parse(text.NewReader([]byte(body)))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*WikiLink); ok && entering {
			out[link.Offset] = true
		}
		return ast.WalkContinue, nil
	})
	return out
}

// toLink interprets one WikiLink node: the part before a "|" is the title,
// and a UUID after the "|" makes the link resolved; anything else after the
// "|" is Obsidian's display alias and stays out of the record
// (specs/markdown.md §3.1, §3.2).
func toLink(n *WikiLink) (Link, bool) {
	kind := ref.LinkKindWiki
	if n.Embed {
		kind = ref.LinkKindEmbed
	}
	title, targetID := ParseWikiContent(n.Content)
	if title == "" {
		return Link{}, false
	}
	return Link{Kind: kind, TargetID: targetID, Title: title}, true
}

// ParseWikiContent interprets the raw text between [[ and ]]: the part
// before a "|" is the display title, and a UUID after the "|" makes the link
// resolved; anything else after the "|" is Obsidian's display alias
// (specs/markdown.md §3.1, §3.2). Inside a table the separator is written
// "\|". Renderers use it to turn a WikiLink into an anchor.
func ParseWikiContent(content string) (title string, targetID *uuid.UUID) {
	title, tail := content, ""
	if i := strings.Index(content, "|"); i >= 0 {
		title, tail = strings.TrimSuffix(content[:i], `\`), content[i+1:]
	}
	title = strings.TrimSpace(title)
	if id, err := uuid.Parse(strings.TrimSpace(tail)); err == nil {
		targetID = &id
	}
	return title, targetID
}

// viewCollection reads the collection page UUID from a ThicketView fence
// (specs/markdown.md §3.5); the view UUID is a render-time concern.
func viewCollection(n *ThicketView) (uuid.UUID, bool) {
	for _, line := range n.Content {
		key, value, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(key) != "collection" {
			continue
		}
		if id, err := uuid.Parse(strings.TrimSpace(value)); err == nil {
			return id, true
		}
	}
	return uuid.Nil, false
}

// tagNameRe skips names the tags.name CHECK would reject. The class is a
// deliberate superset of Postgres's [[:space:]] plus U+0085 and the BOM, so
// no name can reach the CHECK and fail the whole save; names with
// exotic spaces are simply not indexed. The front-matter itself is kept
// byte-identical either way.
var tagNameRe = regexp.MustCompile(`^[^\t\n\v\f\r \x{85}\p{Z}\x{FEFF}#,]{1,64}$`)

// ValidTagName reports whether name satisfies the tag-name rule above:
// 1–64 characters, no whitespace, no # and no comma. The admin tag-change
// endpoints validate their inputs with it (API§2.6).
func ValidTagName(name string) bool { return tagNameRe.MatchString(name) }

// tags reads the reserved "tags" property: one string or a list of strings.
// Names are trimmed, invalid names are skipped, and the rest are
// deduplicated case-insensitively (tags are citext); the first spelling
// wins.
func tags(properties map[string]any) []string {
	v, ok := properties["tags"]
	if !ok {
		return nil
	}
	var names []string
	switch t := v.(type) {
	case string:
		names = append(names, t)
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				names = append(names, s)
			}
		}
	default:
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		lower := strings.ToLower(name)
		if name == "" || !tagNameRe.MatchString(name) || seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, name)
	}
	return out
}
