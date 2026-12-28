// Package transfer carries content in and out of Thicket: the Markdown ZIP
// export (specs/markdown.md §6) and the importers of §7. It holds no HTTP
// and no job code; the EXPORT job and the endpoints call into it.
package transfer

import (
	"fmt"
	"regexp"
	"strings"
)

// maxNameBytes caps file and folder names (specs/markdown.md §6).
const maxNameBytes = 120

// nameReplacer swaps the characters a file or folder name may not contain
// (MD§6) for "-".
var nameReplacer = strings.NewReplacer(
	"/", "-", "\\", "-", ":", "-", "*", "-", "?", "-",
	"\"", "-", "<", "-", ">", "-", "|", "-",
)

// controlRe matches the C0 and DEL control characters, also replaced by "-"
// (MD§6).
var controlRe = regexp.MustCompile("[\x00-\x1f\x7f]")

// reservedNames are the names taken by the export layout itself: a sibling
// whose name would collide with them counts as a clash (MD§6). They only
// exist next to the space's own files, so only the top-level sibling set of
// a space reserves them.
var reservedNames = []string{"_space.yaml", "_attachments"}

// SanitizeName applies the MD§6 file-name rules to a page or space title:
// forbidden and control characters become "-", the result is trimmed, capped
// at 120 bytes without splitting a rune. An empty title — or one that is only
// "." or ".." (R7-F09: those are path segments, not names) — becomes
// "Untitled"; the real name rides in thicket.title or _space.yaml.
func SanitizeName(title string) string {
	s := controlRe.ReplaceAllString(nameReplacer.Replace(title), "-")
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." {
		return "Untitled"
	}
	return truncateBytes(s, maxNameBytes)
}

// truncateBytes cuts s to at most n bytes, never in the middle of a rune:
// when byte n falls inside a rune, the cut moves back to that rune's first
// byte.
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}

// NameAllocator hands out clash-free names among siblings (MD§6): the first
// sibling keeps the base name, later ones get " (2)", " (3)", … The allocator
// is per sibling level; a page's ".md" file and its folder for children share
// one base name, so one allocation covers both.
type NameAllocator struct {
	taken map[string]bool
}

// NewNameAllocator returns an allocator for one sibling level. With
// spaceLevel the reserved layout names are already taken.
func NewNameAllocator(spaceLevel bool) *NameAllocator {
	a := &NameAllocator{taken: map[string]bool{}}
	if spaceLevel {
		for _, name := range reservedNames {
			a.taken[name] = true
		}
	}
	return a
}

// Allocate returns a name for base that no earlier allocation used. The base
// is shortened when needed so the suffixed result stays within maxNameBytes.
func (a *NameAllocator) Allocate(base string) string {
	if !a.taken[base] {
		a.taken[base] = true
		return base
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf(" (%d)", i)
		candidate := truncateBytes(base, maxNameBytes-len(suffix)) + suffix
		if !a.taken[candidate] {
			a.taken[candidate] = true
			return candidate
		}
	}
}
