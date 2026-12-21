package main

import (
	"math/rand"
	"strings"
	"testing"
)

// paragraph produces the requested sentence count with real lorem words.
func TestParagraphShape(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	got := paragraph(rnd, 3)
	if !strings.HasSuffix(got, ".") {
		t.Fatalf("missing final period: %q", got)
	}
	if words := len(strings.Fields(got)); words != 3*8 {
		t.Fatalf("word count = %d, want %d", words, 3*8)
	}
	for _, w := range strings.Fields(got) {
		w = strings.TrimSuffix(w, ".")
		if !contains(lorem, w) {
			t.Fatalf("word %q not from the lorem vocabulary", w)
		}
	}
}

// paragraph is deterministic for a fixed seed, so a re-seed with the same
// offsets produces the same prose.
func TestParagraphDeterministic(t *testing.T) {
	a := paragraph(rand.New(rand.NewSource(7)), 2)
	b := paragraph(rand.New(rand.NewSource(7)), 2)
	if a != b {
		t.Fatalf("same seed produced different paragraphs:\n%q\n%q", a, b)
	}
}

func contains(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
