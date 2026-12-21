package search

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCursorRoundTrip(t *testing.T) {
	id := uuid.New()
	c := encodeCursor(1.399999976158142, id)
	got, err := decodeCursor(c)
	if err != nil {
		t.Fatal(err)
	}
	if got.id != id {
		t.Fatalf("id = %v, want %v", got.id, id)
	}
	if float64(got.rank) != 1.399999976158142 {
		t.Fatalf("rank = %v", got.rank)
	}
	empty, err := decodeCursor("")
	if err != nil || empty != nil {
		t.Fatalf("empty cursor: %v %v", empty, err)
	}
	for _, bad := range []string{"!!!", "W10sInZmZm9d"} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("bad cursor %q: %v, want ErrInvalidCursor", bad, err)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`50%_off\`); got != `50\%\_off\\` {
		t.Fatalf("escapeLike = %q", got)
	}
}

func TestClampLimit(t *testing.T) {
	if defaultLimit != 50 {
		t.Fatalf("search default must be 50 (api.md §1.3), got %d", defaultLimit)
	}
	if clampLimit(0) != defaultLimit || clampLimit(-3) != defaultLimit {
		t.Fatal("default not applied")
	}
	if clampLimit(maxLimit+100) != maxLimit {
		t.Fatal("max not applied")
	}
	if clampLimit(7) != 7 {
		t.Fatal("valid limit changed")
	}
}

// Suggest caps at 10 (api.md §2.6).
func TestClampSuggestLimit(t *testing.T) {
	if clampSuggestLimit(0) != 10 || clampSuggestLimit(-3) != 10 {
		t.Fatal("default not applied")
	}
	if clampSuggestLimit(500) != 10 {
		t.Fatal("max not applied")
	}
	if clampSuggestLimit(4) != 4 {
		t.Fatal("valid limit changed")
	}
}
