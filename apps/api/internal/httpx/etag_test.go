package httpx

import "testing"

func TestIfMatch(t *testing.T) {
	for header, want := range map[string]int{*ETag(7): 7, "7": 7, ` "12" `: 12} {
		if got, err := ParseIfMatch(header); err != nil || got != want {
			t.Errorf("ParseIfMatch(%q) = %d, %v; want %d", header, got, err, want)
		}
	}
	for _, header := range []string{"", `""`, "0", "-1", "abc", `W/"7"`} {
		if got, err := ParseIfMatch(header); err == nil {
			t.Errorf("ParseIfMatch(%q) = %d, want an error", header, got)
		}
	}
}
