package search

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
)

// IndexHandler is the job.Handler for SEARCH_INDEX outbox jobs: the page
// whose index needs a push (the page package's searchDoc payload). The
// Postgres backend keeps the index in the generated tsvector column, so
// the push is a no-op; the job still runs and completes so the outbox
// drains and failures stay visible (R2-F01).
func IndexHandler(backend Searcher) job.Handler {
	return func(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
		var p struct {
			PageID string `json:"pageId"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("decode search index payload: %w", err)
		}
		id, err := uuid.Parse(p.PageID)
		if err != nil {
			return nil, fmt.Errorf("search index payload pageId: %w", err)
		}
		if err := backend.Index(ctx, Doc{PageID: id}); err != nil {
			return nil, fmt.Errorf("index page %s: %w", id, err)
		}
		return json.RawMessage(`{}`), nil
	}
}
