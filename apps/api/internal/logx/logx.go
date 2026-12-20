// Package logx sets up slog and keeps an in-memory ring buffer of recent log
// lines for the admin logs endpoint (specs/api.md §2.11).
package logx

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// New returns the process logger for the given level ("debug", "info",
// "warn", "error") and format ("json" or "text"), wrapped in a ring-buffer
// handler that keeps the last n lines in memory.
func New(level, format string, n int) (*slog.Logger, *RingHandler) {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: lvl}
	var base slog.Handler
	if format == "text" {
		base = slog.NewTextHandler(os.Stdout, opts)
	} else {
		base = slog.NewJSONHandler(os.Stdout, opts)
	}
	ring := NewRing(base, n)
	return slog.New(ring), ring
}

// RingHandler passes log records to an inner handler and keeps the rendered
// message of each record in a fixed-size ring buffer. Used by
// GET /api/v1/system/logs (specs/api.md §2.11). Handlers derived with
// WithAttrs/WithGroup share the same buffer.
type RingHandler struct {
	inner slog.Handler
	buf   *ringBuffer
}

// ringBuffer is the shared, locked storage behind RingHandler.
type ringBuffer struct {
	mu    sync.Mutex
	lines []string
	size  int
}

// NewRing wraps h with a buffer of at most n lines.
func NewRing(h slog.Handler, n int) *RingHandler {
	if n <= 0 {
		n = 1000
	}
	return &RingHandler{inner: h, buf: &ringBuffer{size: n}}
}

// Enabled implements slog.Handler.
func (r *RingHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return r.inner.Enabled(ctx, l)
}

// Handle implements slog.Handler.
func (r *RingHandler) Handle(ctx context.Context, rec slog.Record) error {
	msg := rec.Message
	if rec.NumAttrs() > 0 {
		var b strings.Builder
		b.WriteString(rec.Message)
		rec.Attrs(func(a slog.Attr) bool {
			fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
			return true
		})
		msg = b.String()
	}
	r.buf.mu.Lock()
	if len(r.buf.lines) < r.buf.size {
		r.buf.lines = append(r.buf.lines, msg)
	} else {
		copy(r.buf.lines, r.buf.lines[1:])
		r.buf.lines[r.buf.size-1] = msg
	}
	r.buf.mu.Unlock()
	return r.inner.Handle(ctx, rec)
}

// WithAttrs implements slog.Handler.
func (r *RingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &RingHandler{inner: r.inner.WithAttrs(attrs), buf: r.buf}
}

// WithGroup implements slog.Handler.
func (r *RingHandler) WithGroup(name string) slog.Handler {
	return &RingHandler{inner: r.inner.WithGroup(name), buf: r.buf}
}

// Lines returns the buffered log lines, oldest first.
func (r *RingHandler) Lines() []string {
	r.buf.mu.Lock()
	defer r.buf.mu.Unlock()
	return append([]string(nil), r.buf.lines...)
}
