package collection

import (
	"encoding/json"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// TestQueryInputFromRequestGroup covers the group mapping of the query
// endpoint (COL§3.1): a group's `value` is required, so an explicit null is
// the "No value" group, while an absent `group` narrows nothing.
func TestQueryInputFromRequestGroup(t *testing.T) {
	decode := func(body string) *openapi.CollectionQueryRequest {
		var req openapi.CollectionQueryRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		return &req
	}

	// An explicit null value selects the "No value" group.
	in, err := queryInputFromRequest(decode(`{"group":{"value":null}}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Group == nil || in.Group.Value != nil {
		t.Fatalf("null group = %#v, want the nil-valued No value group", in.Group)
	}

	// A string value passes through.
	in, err = queryInputFromRequest(decode(`{"group":{"value":"Todo"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Group == nil || in.Group.Value != "Todo" {
		t.Fatalf("group = %#v, want Todo", in.Group)
	}

	// No group key: no narrowing.
	in, err = queryInputFromRequest(decode(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Group != nil {
		t.Fatalf("group = %#v, want none", in.Group)
	}
}
