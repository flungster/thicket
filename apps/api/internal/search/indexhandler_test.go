package search

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// fakeSearcher records Index calls so the outbox handler can be tested
// without a database: IndexHandler never queries through its Queries.
type fakeSearcher struct {
	indexed []Doc
}

// Search and Suggest are never reached by the handler.
func (f *fakeSearcher) Search(context.Context, Query) (Results, error) {
	return Results{}, nil
}

func (f *fakeSearcher) Suggest(context.Context, SuggestQuery) ([]Hit, error) {
	return nil, nil
}

func (f *fakeSearcher) Index(_ context.Context, docs ...Doc) error {
	f.indexed = append(f.indexed, docs...)
	return nil
}

func (f *fakeSearcher) Delete(context.Context, ...uuid.UUID) error {
	return nil
}

func (f *fakeSearcher) Reindex(context.Context, func(done, total int)) error {
	return nil
}

// The SEARCH_INDEX outbox handler: a malformed payload or an unknown page
// id fails the job, a good one pushes the doc and completes.
func TestIndexHandler(t *testing.T) {
	t.Parallel()
	fake := &fakeSearcher{}
	h := IndexHandler(fake)

	if _, err := h(context.Background(), nil, json.RawMessage(`{not json`)); err == nil {
		t.Fatal("malformed payload: want error")
	}
	if _, err := h(context.Background(), nil,
		json.RawMessage(`{"pageId":"not-a-uuid"}`)); err == nil {
		t.Fatal("bad uuid: want error")
	}

	id := uuid.New()
	body, err := h(context.Background(), nil,
		json.RawMessage(`{"pageId":"`+id.String()+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{}` {
		t.Fatalf("result = %s", body)
	}
	if len(fake.indexed) != 1 || fake.indexed[0].PageID != id {
		t.Fatalf("indexed = %+v", fake.indexed)
	}
}
