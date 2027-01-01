//go:build integration

package api_test

// Tag-change endpoints (V1.2-T13a, API§2.6 "Tag changes"): admin-only
// access, the 202 TAG_CHANGE job with its payload, and the 400/404/409
// guards. The rewrite the job performs is covered by the T13b tests.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// newTagHarness wires the full server and signs the setup account in as
// the admin; tags are seeded per test.
func newTagHarness(t *testing.T) (*harness, *cookieJar) {
	t.Helper()
	h := newFullHarness(t)
	admin := newJar()
	runSetup(t, h, admin)
	return h, admin
}

// tagChangeJob decodes the 202 body, loads the job and checks it is a
// TAG_CHANGE; it returns the payload for the caller to inspect.
func tagChangeJob(t *testing.T, h *harness, body []byte) map[string]any {
	t.Helper()
	var accepted struct {
		JobID string `json:"jobId"`
	}
	if err := json.Unmarshal(body, &accepted); err != nil {
		t.Fatalf("decode 202 body: %v", err)
	}
	job, err := h.q.GetJobById(context.Background(), pgutil.UUID(uuid.MustParse(accepted.JobID)))
	if err != nil {
		t.Fatalf("load job %s: %v", accepted.JobID, err)
	}
	if job.JobKindKey != ref.JobKindTagChange {
		t.Fatalf("job kind = %q, want TAG_CHANGE", job.JobKindKey)
	}
	var payload map[string]any
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		t.Fatalf("decode job payload: %v", err)
	}
	return payload
}

func TestTagChangeEndpoints(t *testing.T) {
	t.Parallel()
	h, admin := newTagHarness(t)

	// On real pages: a tag no live page carries does not count (API§2.6).
	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Tagged"})
	for _, name := range []string{"guides", "manual", "obsolete"} {
		newSpacePage(t, h, admin, spaceID, name, map[string]any{"frontmatterRaw": "tags: " + name + "\n"})
	}

	t.Run("non-admins are refused", func(t *testing.T) {
		member := signInUser(t, h, "tagmember", "MEMBER")
		for _, path := range []string{"/tags/rename", "/tags/merge", "/tags/delete"} {
			res, _ := h.do(t, http.MethodPost, path,
				map[string]string{"name": "guides", "to": "x", "into": "manual"}, member)
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("POST %s as member: got %d, want 403", path, res.StatusCode)
			}
		}
	})

	t.Run("unknown tags are 404", func(t *testing.T) {
		cases := []struct{ path, body string }{
			{"/tags/rename", `{"name":"ghost","to":"x"}`},
			{"/tags/merge", `{"name":"ghost","into":"manual"}`},
			{"/tags/merge", `{"name":"guides","into":"ghost"}`},
			{"/tags/delete", `{"name":"ghost"}`},
		}
		for _, c := range cases {
			res, _ := h.do(t, http.MethodPost, c.path, json.RawMessage(c.body), admin)
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("POST %s %s: got %d, want 404", c.path, c.body, res.StatusCode)
			}
		}
	})

	t.Run("invalid names are 400", func(t *testing.T) {
		cases := []struct {
			path, body, field string
		}{
			{"/tags/rename", `{"name":"guides","to":"two words"}`, "to"},
			{"/tags/merge", `{"name":"guides","into":"a,b"}`, "into"},
		}
		for _, c := range cases {
			res, _ := h.do(t, http.MethodPost, c.path, json.RawMessage(c.body), admin)
			if res.StatusCode != http.StatusBadRequest {
				t.Errorf("POST %s %s: got %d, want 400", c.path, c.body, res.StatusCode)
			}
		}
	})

	t.Run("rename enqueues a job", func(t *testing.T) {
		res, out := h.do(t, http.MethodPost, "/tags/rename",
			map[string]string{"name": "guides", "to": "handbook"}, admin)
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("got %d, want 202: %s", res.StatusCode, out)
		}
		payload := tagChangeJob(t, h, out)
		if payload["from"] != "guides" || payload["to"] != "handbook" {
			t.Errorf("payload = %v, want from=guides to=handbook", payload)
		}
	})

	t.Run("a case-only rename is allowed", func(t *testing.T) {
		res, out := h.do(t, http.MethodPost, "/tags/rename",
			map[string]string{"name": "guides", "to": "GUIDES"}, admin)
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("got %d, want 202: %s", res.StatusCode, out)
		}
	})

	t.Run("renaming onto another live tag is 409", func(t *testing.T) {
		res, _ := h.do(t, http.MethodPost, "/tags/rename",
			map[string]string{"name": "guides", "to": "manual"}, admin)
		if res.StatusCode != http.StatusConflict {
			t.Errorf("got %d, want 409", res.StatusCode)
		}
	})

	t.Run("merging a tag into itself is 400", func(t *testing.T) {
		res, _ := h.do(t, http.MethodPost, "/tags/merge",
			map[string]string{"name": "manual", "into": "MANUAL"}, admin)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("got %d, want 400", res.StatusCode)
		}
	})

	t.Run("merge enqueues a job onto the target's spelling", func(t *testing.T) {
		res, out := h.do(t, http.MethodPost, "/tags/merge",
			map[string]string{"name": "guides", "into": "manual"}, admin)
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("got %d, want 202: %s", res.StatusCode, out)
		}
		payload := tagChangeJob(t, h, out)
		if payload["from"] != "guides" || payload["to"] != "manual" {
			t.Errorf("payload = %v, want from=guides to=manual", payload)
		}
	})

	t.Run("delete enqueues a job without a target", func(t *testing.T) {
		res, out := h.do(t, http.MethodPost, "/tags/delete",
			map[string]string{"name": "obsolete"}, admin)
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("got %d, want 202: %s", res.StatusCode, out)
		}
		payload := tagChangeJob(t, h, out)
		if payload["from"] != "obsolete" || payload["to"] != nil {
			t.Errorf("payload = %v, want from=obsolete and no to", payload)
		}
	})
}
