package pgutil

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestKeysetCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 22, 8, 30, 0, 123456789, time.UTC)
	id := uuid.MustParse("2f1b6c37-3f4a-4d6e-9c2a-7b1d5e8f0a11")
	at2, id2, err := DecodeKeyset(EncodeKeyset(at, id))
	if err != nil {
		t.Fatal(err)
	}
	if !at2.Equal(at) {
		t.Fatalf("time = %v, want %v", at2, at)
	}
	if id2 != id {
		t.Fatalf("id = %v, want %v", id2, id)
	}
}

func TestPageWindow(t *testing.T) {
	rows := []int{1, 2, 3}
	if page, more := PageWindow(rows, 3); more || len(page) != 3 {
		t.Fatalf("exact page: got %v, more=%v", page, more)
	}
	page, more := PageWindow(rows, 2)
	if !more || len(page) != 2 || page[0] != 1 || page[1] != 2 {
		t.Fatalf("overflow page: got %v, more=%v", page, more)
	}
}

func TestKeysetCursorRejectsGarbage(t *testing.T) {
	for _, bad := range []string{"!!!", "", "bm90LWEtY3Vyc29y", "MjAyNi0xMi0yMlQwODozMDowMFos"} {
		if _, _, err := DecodeKeyset(bad); !errors.Is(err, ErrKeyset) {
			t.Fatalf("cursor %q: want ErrKeyset, got %v", bad, err)
		}
	}
}

func TestClampLimit(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{0, DefaultLimit},
		{-5, DefaultLimit},
		{10, 10},
		{MaxLimit, MaxLimit},
		{500, MaxLimit}, // over the max clamps, does not reset (specs/api.md §1.3)
	} {
		if got := ClampLimit(tc.in); got != tc.want {
			t.Fatalf("ClampLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
