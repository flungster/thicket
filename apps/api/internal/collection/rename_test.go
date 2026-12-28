package collection

import (
	"encoding/json"
	"maps"
	"reflect"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Two properties can have an option of the same name. The board's columns are
// the options of the grouped one only.
func TestRewriteRenamesLeavesOtherBoardColumns(t *testing.T) {
	const board = `{"groupBy":"status","board":{"columnOrder":["Low","High"]}}`
	for _, tc := range []struct {
		key, want string
		changed   bool
	}{
		{"priority", `{"groupBy":"status","board":{"columnOrder":["Low","High"]}}`, false},
		{"status", `{"groupBy":"status","board":{"columnOrder":["Minor","High"]}}`, true},
	} {
		def, err := decodeViewDefinition([]byte(board))
		if err != nil {
			t.Fatal(err)
		}
		changed := renameInDefinition(&def, []OptionRename{{Key: tc.key, From: "Low", To: "Minor"}})
		got, err := json.Marshal(def)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want || changed != tc.changed {
			t.Errorf("rename on %s: %s (changed %v), want %s", tc.key, got, changed, tc.want)
		}
	}
}

// rewriteCases are view definitions with what a schema change makes of them:
// "gone" is removed, "due" goes from DATE to TEXT, "grp" from SELECT to TEXT,
// and the options "Low" and "High" of "level" trade names. "" means unchanged.
var rewriteCases = []struct {
	name, def, pruned, renamed string
	board                      bool
}{
	{"empty", `{}`, ``, ``, false},
	{"nulls", `{"columns":null,"filter":null,"sort":null,"groupBy":null,"rowOrder":null}`, ``, ``, false},
	{"empty lists stay", `{"columns":[],"sort":[]}`, ``, ``, false},
	{"false and zero stay", `{"filter":{"and":[{"property":"done","op":"EQ","value":false},{"property":"num","op":"EQ","value":0},{"property":"title","op":"EQ","value":""},{"property":"level","op":"IS_EMPTY"}]},"sort":[{"property":"gone","direction":"ASC"}]}`, `{"filter":{"and":[{"op":"EQ","property":"done","value":false},{"op":"EQ","property":"num","value":0},{"op":"EQ","property":"title","value":""},{"op":"IS_EMPTY","property":"level"}]}}`, ``, false},
	{"condition of a removed column", `{"filter":{"property":"gone","op":"EQ","value":"x"}}`, `{}`, ``, false},
	{"condition the new type forbids", `{"filter":{"property":"due","op":"GT","value":"2026-01-01"}}`, `{}`, ``, false},
	{"one survivor unwraps", `{"filter":{"and":[{"property":"gone","op":"EQ","value":"x"},{"property":"level","op":"EQ","value":"Low"}]}}`, `{"filter":{"op":"EQ","property":"level","value":"Low"}}`, `{"filter":{"and":[{"op":"EQ","property":"gone","value":"x"},{"op":"EQ","property":"level","value":"High"}]}}`, false},
	{"nested group collapses", `{"filter":{"or":[{"and":[{"property":"gone","op":"IS_EMPTY"}]},{"property":"title","op":"CONTAINS","value":"a"},{"property":"level","op":"IN","value":["Low","High","Mid"]}]}}`, `{"filter":{"or":[{"op":"CONTAINS","property":"title","value":"a"},{"op":"IN","property":"level","value":["Low","High","Mid"]}]}}`, `{"filter":{"or":[{"and":[{"op":"IS_EMPTY","property":"gone"}]},{"op":"CONTAINS","property":"title","value":"a"},{"op":"IN","property":"level","value":["High","Low","Mid"]}]}}`, false},
	{"whole tree goes", `{"filter":{"or":[{"and":[{"property":"gone","op":"IS_EMPTY"}]},{"property":"due","op":"LT","value":"TODAY"}]}}`, `{}`, ``, false},
	{"group of one stays", `{"filter":{"and":[{"property":"level","op":"NEQ","value":"High"}]}}`, ``, `{"filter":{"and":[{"op":"NEQ","property":"level","value":"Low"}]}}`, false},
	{"sort", `{"sort":[{"property":"gone","direction":"ASC"},{"property":"title","direction":"DESC"}],"columns":[{"key":"gone","width":100},{"key":"level"}]}`, `{"columns":[{"key":"gone","width":100},{"key":"level"}],"sort":[{"direction":"DESC","property":"title"}]}`, ``, false},
	{"groupBy removed", `{"groupBy":"gone"}`, `{}`, ``, false},
	{"groupBy retyped", `{"groupBy":"grp"}`, `{}`, ``, false},
	{"groupBy kept", `{"groupBy":"level"}`, ``, ``, false},
	{"board", `{"groupBy":"level","board":{"cardProperties":[],"columnOrder":["Low","Mid","High"],"hideEmptyGroups":false}}`, ``, `{"board":{"cardProperties":[],"columnOrder":["High","Mid","Low"],"hideEmptyGroups":false},"groupBy":"level"}`, true},
	{"board keeps a removed groupBy", `{"groupBy":"gone","board":{"cardProperties":["due"],"columnOrder":["Low"]}}`, ``, ``, true},
	{"null value", `{"filter":{"and":[{"property":"title","op":"CONTAINS","value":null},{"property":"level","op":"EQ","value":"Low"}]},"sort":[{"property":"gone","direction":"ASC"}]}`, `{"filter":{"and":[{"op":"CONTAINS","property":"title","value":null},{"op":"EQ","property":"level","value":"Low"}]}}`, `{"filter":{"and":[{"op":"CONTAINS","property":"title","value":null},{"op":"EQ","property":"level","value":"High"}]},"sort":[{"direction":"ASC","property":"gone"}]}`, false},
}

// rewriteSchemas is the schema change behind rewriteCases, before and after.
func rewriteSchemas() (before, after Schema) {
	options := []Option{{Value: "Low"}, {Value: "Mid"}, {Value: "High"}}
	shared := []Property{
		{Key: "level", Name: "Level", Type: ref.PropertyTypeSelect, Options: options},
		{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
		{Key: "num", Name: "Num", Type: ref.PropertyTypeNumber},
	}
	before = Schema{Properties: append([]Property{
		{Key: "gone", Name: "Gone", Type: ref.PropertyTypeSelect},
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
		{Key: "grp", Name: "Grp", Type: ref.PropertyTypeSelect},
	}, shared...)}
	after = Schema{Properties: append([]Property{
		{Key: "due", Name: "Due", Type: ref.PropertyTypeText},
		{Key: "grp", Name: "Grp", Type: ref.PropertyTypeText},
	}, shared...)}
	return before, after
}

func TestDefinitionRewrites(t *testing.T) {
	before, after := rewriteSchemas()
	for _, tc := range rewriteCases {
		t.Run(tc.name, func(t *testing.T) {
			viewType := ref.ViewTypeTable
			if tc.board {
				viewType = ref.ViewTypeBoard
			}
			check := func(what, want string, change func(*ViewDefinition) bool) {
				t.Helper()
				def, err := decodeViewDefinition([]byte(tc.def))
				if err != nil {
					t.Fatal(err)
				}
				changed := change(&def)
				if changed != (want != "") {
					t.Errorf("%s: changed = %v", what, changed)
				}
				if want == "" {
					want = tc.def
				}
				got, err := json.Marshal(def)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(settings(t, got), settings(t, []byte(want))) {
					t.Errorf("%s: %s, want %s", what, got, want)
				}
			}
			check("prune", tc.pruned, func(def *ViewDefinition) bool { return pruneDefinition(def, viewType, before, after) })
			check("rename", tc.renamed, func(def *ViewDefinition) bool {
				return renameInDefinition(def, []OptionRename{{Key: "level", From: "Low", To: "High"}, {Key: "level", From: "High", To: "Low"}})
			})
		})
	}
}

// settings decodes a definition for comparison. A top-level null means the same
// as a missing field.
func settings(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	maps.DeleteFunc(out, func(_ string, v any) bool { return v == nil })
	return out
}
