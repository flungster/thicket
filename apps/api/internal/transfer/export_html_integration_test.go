//go:build integration

package transfer_test

// The HTML export snapshot (M6-T02 done-when): a fixture workspace's pages
// export to self-contained HTML files whose bytes are stable across runs —
// the run-specific parts (UUIDs, the inline stylesheets) are normalized
// away before comparing with the golden file.

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/transfer"
)

var updateHTMLGolden = flag.Bool("update-html", false, "rewrite the golden HTML export")

// htmlEntry is one exported file in the golden manifest.
type htmlEntry struct {
	Name string `json:"name"`
	HTML string `json:"html"`
}

var (
	htmlUUIDRe  = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	htmlStyleRe = regexp.MustCompile(`(?s)<style>.*?</style>`)
)

// normalizeHTML blanks the run-specific parts: the ids (attachment links,
// row links) and the inline CSS (long, and a style change should not churn
// the golden). Everything else — markup, classes, the image data URI — is
// compared byte for byte.
func normalizeHTML(name, html string) htmlEntry {
	return htmlEntry{
		Name: name,
		HTML: htmlStyleRe.ReplaceAllString(htmlUUIDRe.ReplaceAllString(html, "<uuid>"), "<style>…</style>"),
	}
}

func TestGoldenPageHTMLExport(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	// The content-rich page (links, embed, image) and a linked-attachment
	// page; the collection shows the plain row list.
	targets := []struct {
		key  string
		file string
	}{
		{"getting", "Getting Started.html"},
		{"deep", "Deep One.html"},
		{"tasks", "Tasks.html"},
	}

	outDir := t.TempDir()
	got := make([]htmlEntry, 0, len(targets))
	for _, target := range targets {
		path, err := f.exporter.ExportHTML(ctx, transfer.Options{
			Scope:  ref.ExportScopePage,
			PageID: f.pages[target.key],
			OutDir: outDir,
		})
		if err != nil {
			t.Fatalf("export html %s: %v", target.key, err)
		}
		if filepath.Base(path) != target.file {
			t.Errorf("export file = %s, want %s", filepath.Base(path), target.file)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, normalizeHTML(target.file, string(data)))
	}

	manifest, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	goldenPath := filepath.Join("testdata", "golden", "page-export-html.json")
	if *updateHTMLGolden {
		if err := os.WriteFile(goldenPath, append(manifest, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	wantRaw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	var want []htmlEntry
	if err := json.Unmarshal(wantRaw, &want); err != nil {
		t.Fatal(err)
	}
	if string(manifest)+"\n" != string(wantRaw) {
		t.Errorf("HTML export does not match the golden file (run with -update-html to rewrite)")
	}
}
