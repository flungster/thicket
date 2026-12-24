//go:build integration

package share_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestSubtreeTreeListed: a published page lists the whole nested tree of
// live pages under it (R5-F19, specs/api.md §2.8 "a page shows its title,
// body and the subpage tree only"), not just its direct children. Pages
// outside the subtree stay out of the document.
func TestSubtreeTreeListed(t *testing.T) {
	h := newPHarness(t)

	root := h.createPage(t, "Root", "", "Root body.")
	child := h.createPage(t, "Child page", root.String(), "Child body.")
	grand := h.createPage(t, "Grand page", child.String(), "Deep body.")
	outside := h.createPage(t, "Outside page", "", "Outside body.")

	published := h.publishShare(t, root, nil)
	token := published.Token

	resp, body := h.get(t, "/share/"+token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body)
	}

	if !strings.Contains(body, "Grand page") {
		t.Errorf("grandchild not listed:\n%s", body)
	}

	if !strings.Contains(body, "/p/"+child.String()) ||
		!strings.Contains(body, "/p/"+grand.String()) {
		t.Errorf("tree links missing:\n%s", body)
	}

	if strings.Contains(body, "Outside page") || strings.Contains(body, outside.String()) {
		t.Errorf("page outside the subtree listed:\n%s", body)
	}

	// A nested page opens through its own route and lists what is below it.
	resp, body = h.get(t, "/share/"+token+"/p/"+child.String())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subpage status = %d:\n%s", resp.StatusCode, body)
	}

	if !strings.Contains(body, "Grand page") {
		t.Errorf("subpage tree missing the grandchild:\n%s", body)
	}

	if strings.Contains(body, "Outside page") {
		t.Errorf("outside page listed on the subpage:\n%s", body)
	}

	if strings.Contains(body, "Root") {
		t.Errorf("ancestor listed on the subpage:\n%s", body)
	}
}
