package search

import (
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
		if _, err := decodeCursor(bad); err == nil {
			t.Fatalf("accepted bad cursor %q", bad)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`50%_off\`); got != `50\%\_off\\` {
		t.Fatalf("escapeLike = %q", got)
	}
}

func TestClampLimit(t *testing.T) {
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
