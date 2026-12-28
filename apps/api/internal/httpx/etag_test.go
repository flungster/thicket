package httpx

import "testing"

func TestIfMatch(t *testing.T) {
	for _, header := range []string{*ETag(7), "7", ` "7" `} {
		if got, err := ParseIfMatch(header); err != nil || got != 7 {
			t.Errorf("ParseIfMatch(%q) = %d, %v; want 7", header, got, err)
		}
	}
	for _, header := range []string{"", `""`, "0", "-1", "abc", `W/"7"`} {
		if got, err := ParseIfMatch(header); err == nil {
			t.Errorf("ParseIfMatch(%q) = %d, want an error", header, got)
		}
	}
}
