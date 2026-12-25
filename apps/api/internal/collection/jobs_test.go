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
	multi := ref.PropertyTypeMultiSelect
	date := ref.PropertyTypeDate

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
		{"list to text rejects", multi, text, []any{"a"}, nil, false},
		{"string to date", text, date, "2027-01-20", "2027-01-20", true},
		{"number to date rejects", number, date, float64(1), nil, false},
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
	if v, ok := renameValue("status", "Todo", "Backlog", "Todo"); !ok || v != "Backlog" {
		t.Fatalf("bare rename: %v %v", v, ok)
	}
	if _, ok := renameValue("status", "Todo", "Backlog", "Doing"); ok {
		t.Fatal("a different value must not convert")
	}
	v, ok := renameValue("tags", "a", "z", []any{"a", "b"})
	if !ok {
		t.Fatal("list rename must convert")
	}
	list := v.([]any)
	if len(list) != 2 || list[0] != "z" || list[1] != "b" {
		t.Fatalf("list = %v", list)
	}
	if _, ok := renameValue("tags", "x", "z", []any{"a"}); ok {
		t.Fatal("a list without the old value must not convert")
	}
	if _, ok := renameValue("tags", "a", "z", float64(1)); ok {
		t.Fatal("non-string values must not convert")
	}
}
