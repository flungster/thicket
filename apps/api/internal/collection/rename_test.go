package collection

import (
	"encoding/json"
	"testing"
)

// Two properties can have an option of the same name. The board's columns are
// the options of the grouped one only.
func TestRewriteRenamesLeavesOtherBoardColumns(t *testing.T) {
	const board = `{"groupBy":"status","board":{"columnOrder":["Low","High"]}}`
	for _, tc := range []struct {
		key, want string
		changed   bool
	}{
		{"priority", `{"board":{"columnOrder":["Low","High"]},"groupBy":"status"}`, false},
		{"status", `{"board":{"columnOrder":["Minor","High"]},"groupBy":"status"}`, true},
	} {
		var def map[string]any
		if err := json.Unmarshal([]byte(board), &def); err != nil {
			t.Fatal(err)
		}
		changed := rewriteRenames(def, []OptionRename{{Key: tc.key, From: "Low", To: "Minor"}})
		got, err := json.Marshal(def)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want || changed != tc.changed {
			t.Errorf("rename on %s: %s (changed %v), want %s", tc.key, got, changed, tc.want)
		}
	}
}
