package render

// The sanitize pass: bluemonday's UGC policy extended with exactly what
// specs/markdown.md §5 lists — details/summary (already in UGC), mark, the
// callout div classes, disabled task-list checkboxes and the class
// attributes Chroma and the Thicket renderers emit. Relative URLs must
// survive because attachment links are share-relative; schemes stay limited
// to the UGC set, so javascript: and data: URLs are dropped.

import (
	"regexp"
	"sync"

	"github.com/microcosm-cc/bluemonday"
)

// classRe allows the class values this pipeline itself emits: word
// characters, spaces, hyphens and underscores — nothing else.
var classRe = regexp.MustCompile(`^[A-Za-z0-9 _-]*$`)

var (
	policyOnce sync.Once
	policyVal  *bluemonday.Policy
)

func policy() *bluemonday.Policy {
	policyOnce.Do(func() {
		p := bluemonday.UGCPolicy()
		// Share-relative hrefs (/share/…, #anchors) must survive.
		p.AllowRelativeURLs(true)
		// markdown.md §5: mark.
		p.AllowElements("mark")
		// markdown.md §5: task-list checkboxes, rendered disabled. The UGC
		// policy strips every attribute it does not know, so an <input>
		// here can only carry type/checked/disabled.
		p.AllowElements("input")
		p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
		p.AllowAttrs("checked", "disabled").OnElements("input")
		// markdown.md §5: the callout div classes and the Chroma classes.
		p.AllowAttrs("class").Matching(classRe).OnElements("a", "span", "div", "pre", "code")
		p.AllowAttrs("data-callout").Matching(regexp.MustCompile(`^[A-Z]+$`)).OnElements("div")
		policyVal = p
	})
	return policyVal
}

// sanitize runs the UGC pass; it is the second line of defense behind the
// renderers, which already escape or omit raw HTML.
func sanitize(html string) string {
	return policy().Sanitize(html)
}
