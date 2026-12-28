// pagefile.go — page files of a Markdown ZIP export (specs/markdown.md §6,
// §2.1): the thicket: front-matter merge, the linkStyle conversion and the
// attachment URL rewriting. Everything here is pure: the writer (export.go)
// resolves paths and hands in the rows.

package transfer

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v4"

	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
)

// LinkStyle is the export option of the same name (MD§6): WIKI keeps page
// links as [[…]] syntax (Obsidian reads the export directly), RELATIVE turns
// resolved links into standard relative Markdown links.
type LinkStyle string

const (
	// LinkStyleWiki is the default.
	LinkStyleWiki LinkStyle = "WIKI"
	// LinkStyleRelative converts resolved links to relative Markdown links.
	LinkStyleRelative LinkStyle = "RELATIVE"
)

// ParseLinkStyle validates the API's linkStyle value; the empty string means
// the default, WIKI.
func ParseLinkStyle(s string) (LinkStyle, error) {
	switch LinkStyle(strings.ToUpper(s)) {
	case "":
		return LinkStyleWiki, nil
	case LinkStyleWiki:
		return LinkStyleWiki, nil
	case LinkStyleRelative:
		return LinkStyleRelative, nil
	default:
		return "", fmt.Errorf("unknown linkStyle %q", s)
	}
}

// Collection is the thicket.collection payload of a collection page: the
// schema document and its views, each view with its id so an importer can
// remap thicket-view blocks (MD§6).
type Collection struct {
	Schema json.RawMessage
	Views  []collection.ExportedView
}

// PageFile is one page's export file, fully resolved.
type PageFile struct {
	ID             string
	Title          string
	Icon           string // empty = no icon
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Order          int    // 1-based place among the siblings in the export
	FileName       string // clash-free base name, without the .md extension
	FrontmatterRaw string
	ContentMd      string
	LinkStyle      LinkStyle
	Collection     *Collection // nil for a plain page

	// ResolvePage returns the target's path relative to this page's
	// directory when the target is part of the export.
	ResolvePage func(targetID string) (string, bool)
	// ResolveAttachment returns the attachment's path relative to this
	// page's directory when the attachment is part of the export.
	ResolveAttachment func(fileID string) (string, bool)
}

// RenderPageFile renders one page as a file: the body with rewritten links,
// then the front-matter with the user's text kept byte-identical above the
// appended thicket: block (MD§6).
func RenderPageFile(p PageFile) (string, error) {
	body := p.ContentMd
	if p.ResolveAttachment != nil {
		body = rewriteAttachmentLinks(body, p.ResolveAttachment)
	}
	body = rewritePageLinks(body, p)

	fm, err := mergeThicket(p)
	if err != nil {
		return "", err
	}
	return frontmatter.Join(fm, body), nil
}

// mergeThicket appends the thicket: block after the user's front-matter text.
// The reserved key is never stored in frontmatterRaw (MD§2.1), so the input
// text cannot contain it.
func mergeThicket(p PageFile) (string, error) {
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	set := func(key string, v *yaml.Node) {
		value.Content = append(value.Content, scalarNode(key), v)
	}
	set("id", scalarNode(p.ID))
	if p.Icon != "" {
		set("icon", scalarNode(p.Icon))
	}
	set("createdAt", scalarNode(p.CreatedAt.UTC().Format(time.RFC3339)))
	set("updatedAt", scalarNode(p.UpdatedAt.UTC().Format(time.RFC3339)))
	set("order", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(p.Order)})
	// The real title rides along only when the file name is not exactly it
	// (MD§6): replaced characters, trimming, the length limit, an empty title
	// or a clash suffix.
	if p.FileName != p.Title {
		set("title", scalarNode(p.Title))
	}
	if p.Collection != nil {
		node, err := collection.MarshalCollection(p.Collection.Schema, p.Collection.Views)
		if err != nil {
			return "", err
		}
		set("collection", node)
	}

	block, err := encodeYAML(&yaml.Node{
		Kind:    yaml.MappingNode,
		Tag:     "!!map",
		Content: []*yaml.Node{scalarNode("thicket"), value},
	})
	if err != nil {
		return "", err
	}

	fm := p.FrontmatterRaw
	if fm != "" && !strings.HasSuffix(fm, "\n") {
		fm += "\n"
	}
	return fm + block, nil
}

func scalarNode(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

// encodeYAML encodes a node as front-matter text: two-space indent, no
// document markers (the same contract frontmatter.encodeNode keeps).
func encodeYAML(root *yaml.Node) (string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", fmt.Errorf("encode thicket front-matter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("encode thicket front-matter: %w", err)
	}
	return b.String(), nil
}

// pageLinkRe matches both link forms; the bang captures an embed prefix.
var pageLinkRe = regexp.MustCompile(`(!?)\[\[([^[\]]+)\]\]`)

// rewritePageLinks applies the linkStyle option (MD§6): under RELATIVE a
// resolved Thicket link ([[Title|uuid]]) becomes [Title](relative/path.md).
// Unresolved links, Obsidian aliases ([[target|alias]]) and embeds stay as
// they are; WIKI leaves everything alone.
func rewritePageLinks(body string, p PageFile) string {
	if p.LinkStyle != LinkStyleRelative || p.ResolvePage == nil {
		return body
	}
	return pageLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := pageLinkRe.FindStringSubmatch(match)
		bang, inner := sub[1], sub[2]
		if bang == "!" {
			return match // embeds stay wiki syntax
		}
		display, alias, ok := strings.Cut(inner, "|")
		if !ok {
			return match // unresolved [[Title]] has nothing to point at
		}
		target, err := uuid.Parse(strings.TrimSpace(alias))
		if err != nil {
			return match // Obsidian's [[target|alias]], not a Thicket link
		}
		rel, ok := p.ResolvePage(target.String())
		if !ok {
			return match // target is outside the export
		}
		return fmt.Sprintf("[%s](%s)", display, EncodeRelPath(rel))
	})
}

// fileLinkRe matches attachment links: ](/api/v1/files/<fileId>/<filename>).
// Filenames are sanitized at upload (MD§4) and hold no whitespace or
// parentheses.
var fileLinkRe = regexp.MustCompile(`\]\(/api/v1/files/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})/([^)\s]*)`)

// rewriteAttachmentLinks turns attachment URLs into relative paths into the
// export's _attachments directory (MD§6). Attachments outside the export keep
// their instance URL.
func rewriteAttachmentLinks(body string, resolve func(fileID string) (string, bool)) string {
	return fileLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		id := fileLinkRe.FindStringSubmatch(match)[1]
		target, err := uuid.Parse(id)
		if err != nil {
			return match
		}
		rel, ok := resolve(target.String())
		if !ok {
			return match
		}
		// The match stops before the closing ")", which stays in place.
		return "](" + EncodeRelPath(rel)
	})
}

// EncodeRelPath percent-encodes a slash-separated path for use in a Markdown
// link, leaving the separators alone.
func EncodeRelPath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// RenderSpaceYAML renders a space folder's _space.yaml (MD§6): name,
// description and icon. Visibility and members are not exported.
func RenderSpaceYAML(name string, description, icon *string) (string, error) {
	doc := struct {
		Name        string  `yaml:"name"`
		Description *string `yaml:"description,omitempty"`
		Icon        *string `yaml:"icon,omitempty"`
	}{Name: name, Description: description, Icon: icon}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("encode _space.yaml: %w", err)
	}
	return string(out), nil
}
