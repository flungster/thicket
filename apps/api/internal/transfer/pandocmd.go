// pandocmd.go — the Thicket-extension to Pandoc-Markdown conversion for the
// PDF export (specs/markdown.md §5.1, plan M6-T03): the api converts the
// extensions of §3 into forms Pandoc understands before calling the
// sidecar. Callouts and toggles keep their text as plain Markdown, page
// links keep their display text, embeds and collection views become the
// unavailable-content placeholder, and attachment URLs become references to
// the assets staged alongside the document.

package transfer

import (
	"regexp"
	"strings"
)

// pandocEmbedPlaceholder is what a page embed or collection view becomes in
// a PDF: the same words the server-side rendering uses (MD§3.2, §3.5).
const pandocEmbedPlaceholder = "Embedded content is not available."

var (
	// pandocFileURLRe matches a Markdown image or link whose target is an
	// attachment, with or without a filename suffix.
	pandocFileURLRe = regexp.MustCompile(`(!?)\[([^\]]*)\]\((/api/v1/files/([0-9a-fA-F-]{36})(?:/([^)\s]+))?)\)`)
	// pandocCalloutRe matches the first line of a GitHub-alert callout.
	pandocCalloutRe = regexp.MustCompile(`^(\s*)>\s*\[!(\w+)\]\s*(.*)$`)
	// pandocViewFenceRe matches a whole thicket-view fenced block.
	pandocViewFenceRe = regexp.MustCompile("(?ms)^```thicket-view\\b.*?^```\\s*$")
	// pandocSummaryRe matches a toggle's summary line.
	pandocSummaryRe = regexp.MustCompile(`^\s*<summary>(.*)</summary>\s*$`)
)

// assetSink stages one attachment for the sidecar and returns the file name
// the document should reference; ok is false when the blob is gone.
type assetSink func(id, urlName string) (name string, ok bool)

// toPandocMarkdown rewrites a page body into Markdown for Pandoc: §3
// extensions become plain forms, attachment references go through the sink
// (images become asset references, other links become instance links at
// baseURL or plain text without one).
func toPandocMarkdown(body, baseURL string, sink assetSink) string {
	body = pandocFileURLRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := pandocFileURLRe.FindStringSubmatch(match)
		id, urlName := sub[4], sub[5]
		if sub[1] == "!" {
			name, ok := sink(id, urlName)
			if !ok {
				// A missing blob leaves the alt text, never the URL.
				if alt := strings.TrimSpace(sub[2]); alt != "" {
					return alt
				}
				return ""
			}
			return "![" + sub[2] + "](" + name + ")"
		}
		if baseURL != "" {
			return "[" + sub[2] + "](" + baseURL + sub[3] + ")"
		}
		return sub[2]
	})

	// Page links and embeds (MD§3.1, §3.2): the display text survives, the
	// link cannot; embeds and views become the placeholder.
	body = importLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := importLinkRe.FindStringSubmatch(match)
		if sub[1] == "!" {
			return pandocEmbedPlaceholder
		}
		// MD§3.1: a UUID after the bar is a Thicket target, so the display
		// is the title before it; otherwise it is Obsidian's alias.
		first, second, hasBar := strings.Cut(sub[2], "|")
		if hasBar {
			if isUUIDTarget(second) {
				return strings.TrimSpace(first)
			}
			return strings.TrimSpace(second)
		}
		if isUUIDTarget(first) {
			return pandocEmbedPlaceholder
		}
		return strings.TrimSpace(first)
	})

	// Collection view fences (MD§3.5).
	body = pandocViewFenceRe.ReplaceAllString(body, pandocEmbedPlaceholder)

	return pandocBlocks(body)
}

// pandocBlocks rewrites the block-level extensions line by line: callouts
// (MD§3.3) and toggles (MD§3.4).
func pandocBlocks(body string) string {
	var out strings.Builder
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "<details>" || trimmed == "</details>":
			// The fold has no meaning in a PDF; the text inside stays.
			continue
		case strings.HasPrefix(trimmed, "<summary>"):
			if m := pandocSummaryRe.FindStringSubmatch(line); m != nil {
				out.WriteString("**" + strings.TrimSpace(m[1]) + "**")
				out.WriteString("\n")
				continue
			}
		default:
			if m := pandocCalloutRe.FindStringSubmatch(line); m != nil {
				title := strings.TrimSpace(m[3])
				if title == "" {
					title = strings.ToUpper(m[2])
				}
				out.WriteString(m[1] + "> **" + title + "**")
				out.WriteString("\n")
				continue
			}
		}
		out.WriteString(line)
		out.WriteString("\n")
	}
	return strings.TrimSuffix(out.String(), "\n")
}
