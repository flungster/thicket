package collection

import (
	"reflect"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestConvertValue(t *testing.T) {
	text := ref.PropertyTypeText
	number := ref.PropertyTypeNumber
	checkbox := ref.PropertyTypeCheckbox
	selectT := ref.PropertyTypeSelect
	status := ref.PropertyTypeStatus
	multi := ref.PropertyTypeMultiSelect
	date := ref.PropertyTypeDate
	url := ref.PropertyTypeUrl
	pageLink := ref.PropertyTypePageLink
	person := ref.PropertyTypePerson

	tests := []struct {
		name string
		from ref.PropertyType
		to   ref.PropertyType
		in   any
		want any
		ok   bool
	}{
		{"string to number", text, number, "3", float64(3), true},
		{"number string with space", text, number, " 3.5 ", 3.5, true},
		{"text to number rejects words", text, number, "abc", nil, false},
		{"bool to number rejects", checkbox, number, true, nil, false},
		{"number stays number", number, number, float64(2), float64(2), true},
		{"string to checkbox true", text, checkbox, "true", true, true},
		{"string to checkbox case-insensitive", text, checkbox, "FALSE", false, true},
		{"bool to checkbox stays", checkbox, checkbox, true, true, true},
		{"string to checkbox rejects yes", text, checkbox, "yes", nil, false},
		{"number to checkbox rejects", number, checkbox, float64(1), nil, false},
		{"string to multiselect", text, multi, "a", []any{"a"}, true},
		{"list stays multiselect", multi, multi, []any{"a", "b"}, []any{"a", "b"}, true},
		{"string to select", text, selectT, "Todo", "Todo", true},
		{"one-element list to select", multi, selectT, []any{"Todo"}, "Todo", true},
		{"two-element list to select rejects", multi, selectT, []any{"a", "b"}, nil, false},
		{"string to text", text, text, "x", "x", true},
		{"number to text", number, text, float64(3), "3", true},
		{"fractional number to text", number, text, 2.5, "2.5", true},
		{"bool to text", checkbox, text, true, "true", true},
		{"one-item list to text", multi, text, []any{"a"}, "a", true},
		{"multi-item list to text rejects", multi, text, []any{"a", "b"}, nil, false},
		{"one-item list to url", multi, url, []any{"https://x.io"}, "https://x.io", true},
		{"string to date", text, date, "2027-01-20", "2027-01-20", true},
		{"rfc3339 string to date", text, date, "2027-01-20T10:30:00Z", "2027-01-20T10:30:00Z", true},
		{"impossible date rejects", text, date, "2027-13-45", nil, false},
		{"garbage string to date rejects", text, date, "tomorrow", nil, false},
		{"number to date rejects", number, date, float64(1), nil, false},
		{"number to select as text", number, selectT, float64(3), "3", true},
		{"number to status as text", number, status, float64(1), "1", true},
		{"link string to page link", text, pageLink, "[[Note|deadbeef-1234-5678-9abc-def012345678]]", "[[Note|deadbeef-1234-5678-9abc-def012345678]]", true},
		{"plain string to page link rejects", text, pageLink, "https://x.io", nil, false},
		{"username to person", text, person, "ann.dev_2-x", "ann.dev_2-x", true},
		{"url to person rejects", text, person, "https://x.io/ann", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := convertValue(tc.from, tc.to, tc.in)
			if ok != tc.ok {
				t.Fatalf("convertValue(%v → %v, %v) ok = %v, want %v", tc.from, tc.to, tc.in, ok, tc.ok)
			}
			if ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestRenameValue(t *testing.T) {
	if v, ok := renameValue([]OptionRename{{Key: "status", From: "Todo", To: "Backlog"}}, "status", "Todo"); !ok || v != "Backlog" {
		t.Fatalf("bare rename: %v %v", v, ok)
	}
	if _, ok := renameValue([]OptionRename{{Key: "status", From: "Todo", To: "Backlog"}}, "status", "Doing"); ok {
		t.Fatal("a different value must not convert")
	}
	v, ok := renameValue([]OptionRename{{Key: "tags", From: "a", To: "z"}}, "tags", []any{"a", "b"})
	if !ok {
		t.Fatal("list rename must convert")
	}
	list := v.([]any)
	if len(list) != 2 || list[0] != "z" || list[1] != "b" {
		t.Fatalf("list = %v", list)
	}
	if _, ok := renameValue([]OptionRename{{Key: "tags", From: "x", To: "z"}}, "tags", []any{"a"}); ok {
		t.Fatal("a list without the old value must not convert")
	}
	if _, ok := renameValue([]OptionRename{{Key: "tags", From: "a", To: "z"}}, "tags", float64(1)); ok {
		t.Fatal("non-string values must not convert")
	}
}
