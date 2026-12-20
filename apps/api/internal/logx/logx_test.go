package logx

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestRingKeepsLastN(t *testing.T) {
	ring := NewRing(slog.NewTextHandler(io.Discard, nil), 3)
	log := slog.New(ring)
	for i := range 5 {
		log.Info("line", "n", i)
	}
	lines := ring.Lines()
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	for i, l := range lines {
		if !strings.Contains(l, "line") || !strings.Contains(l, "n") {
			t.Errorf("line %d missing message/attrs: %q", i, l)
		}
	}
	if !strings.HasSuffix(lines[2], "n=4") {
		t.Errorf("expected newest line last, got %q", lines[2])
	}
}

func TestRingSharesBufferAcrossDerivedHandlers(t *testing.T) {
	ring := NewRing(slog.NewTextHandler(io.Discard, nil), 10)
	log := slog.New(ring).With("req", "abc")
	log.Info("hello")
	_ = ring.Handle(context.Background(), slog.Record{})
	if len(ring.Lines()) != 2 {
		t.Errorf("derived handler lines not buffered: %v", ring.Lines())
	}
}

func TestNewRespectsLevelAndFormat(t *testing.T) {
	log, _ := New("error", "text", 10)
	if !log.Enabled(context.Background(), slog.LevelError) {
		t.Error("error level should be enabled")
	}
	if log.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("info should be disabled at error level")
	}
}
