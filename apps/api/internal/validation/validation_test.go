package validation

import (
	"errors"
	"testing"
)

func TestLengthCountsRunes(t *testing.T) {
	e := Errors{}
	e.Length("name", "ééé", 1, 3) // 3 runes, 6 bytes
	if len(e) != 0 {
		t.Fatalf("3 runes within 1-3 flagged: %v", e)
	}
	e.Length("name", "", 1, 3)
	if e["name"] != "must be 1-3 characters" {
		t.Fatalf("empty name: %q", e["name"])
	}
	e.Length("icon", "abcd", 0, 3)
	if e["icon"] != "must be at most 3 characters" {
		t.Fatalf("long icon: %q", e["icon"])
	}
}

func TestErr(t *testing.T) {
	if (Errors{}).Err() != nil {
		t.Fatal("empty Errors must be a nil error")
	}
	err := Errors{"b": "x", "a": "y"}.Err()
	var got Errors
	if !errors.As(err, &got) || got["a"] != "y" {
		t.Fatalf("errors.As: %v", err)
	}
	if err.Error() != "validation failed: a: y; b: x" {
		t.Fatalf("message: %q", err.Error())
	}
}
