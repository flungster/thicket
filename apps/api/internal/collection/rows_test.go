package collection

import (
	"slices"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestOrderGroups(t *testing.T) {
	options := []Option{{Value: "Todo"}, {Value: "Doing"}, {Value: "Done"}}
	for _, tc := range []struct {
		name string
		prop Property
		def  ViewDefinition
		want []string // "" is "No value"
	}{
		{"options, others, no value", Property{Type: ref.PropertyTypeStatus, Options: options}, ViewDefinition{}, []string{"Todo", "Doing", "Done", "Apple", "Zebra", ""}},
		{"board order", Property{Type: ref.PropertyTypeSelect, Options: options}, ViewDefinition{Board: &BoardDef{ColumnOrder: []string{"Done", "Todo"}}}, []string{"Done", "Todo", "Doing", "Zebra", ""}},
		{"unchecked first", Property{Type: ref.PropertyTypeCheckbox}, ViewDefinition{}, []string{"false", "true"}},
		{"people by name", Property{Type: ref.PropertyTypePerson, Options: options}, ViewDefinition{}, []string{"Doing", "Todo", "ann", ""}},
	} {
		items := []GroupItem{}
		for _, v := range slices.Backward(tc.want) {
			item := GroupItem{Value: &v}
			if v == "" {
				item.Value = nil
			}
			items = append(items, item)
		}
		orderGroups(items, tc.prop, tc.def)
		got := []string{}
		for _, item := range items {
			if item.Value == nil {
				got = append(got, "")
			} else {
				got = append(got, *item.Value)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
