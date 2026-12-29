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
	"time"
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

// RingHandler passes log records to an inner handler and keeps each record in
// a fixed-size ring buffer with its level and attributes, so GET
// /api/v1/system/logs (specs/api.md §2.11) can filter by level. Handlers
// derived with WithAttrs/WithGroup share the same buffer.
type RingHandler struct {
	inner slog.Handler
	attrs []slog.Attr // handler-level attrs, for the buffered rendering
	buf   *ringBuffer
}

// ringBuffer is the shared, locked storage behind RingHandler.
type ringBuffer struct {
	mu      sync.Mutex
	entries []Entry
	size    int
}

// Entry is one buffered log line (specs/api.md §2.11). Message carries the
// record's message with its attributes appended as key=value pairs.
type Entry struct {
	Time    time.Time
	Level   slog.Level
	Message string
}

// NewRing wraps h with a buffer of at most n entries.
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
	var b strings.Builder
	b.WriteString(rec.Message)
	// Handler-level attrs (logger.With) are not on the record; render them
	// too so the buffered line matches the emitted one.
	for _, a := range r.attrs {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
	}
	rec.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	})
	r.buf.mu.Lock()
	entry := Entry{Time: rec.Time, Level: rec.Level, Message: b.String()}
	if len(r.buf.entries) < r.buf.size {
		r.buf.entries = append(r.buf.entries, entry)
	} else {
		copy(r.buf.entries, r.buf.entries[1:])
		r.buf.entries[r.buf.size-1] = entry
	}
	r.buf.mu.Unlock()
	return r.inner.Handle(ctx, rec)
}

// WithAttrs implements slog.Handler.
func (r *RingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	merged := make([]slog.Attr, 0, len(r.attrs)+len(attrs))
	merged = append(merged, r.attrs...)
	merged = append(merged, attrs...)
	return &RingHandler{inner: r.inner.WithAttrs(attrs), attrs: merged, buf: r.buf}
}

// WithGroup implements slog.Handler.
func (r *RingHandler) WithGroup(name string) slog.Handler {
	return &RingHandler{inner: r.inner.WithGroup(name), attrs: r.attrs, buf: r.buf}
}

// Entries returns the buffered entries, oldest first. minLevel drops the
// entries below it (a negative level keeps everything).
func (r *RingHandler) Entries(minLevel slog.Level) []Entry {
	all := r.all()
	out := make([]Entry, 0, len(all))
	for _, e := range all {
		if e.Level >= minLevel {
			out = append(out, e)
		}
	}
	return out
}

// Lines returns the buffered log lines, oldest first.
func (r *RingHandler) Lines() []string {
	all := r.all()
	lines := make([]string, len(all))
	for i, e := range all {
		lines[i] = e.Message
	}
	return lines
}

// all returns every buffered entry under the lock.
func (r *RingHandler) all() []Entry {
	r.buf.mu.Lock()
	defer r.buf.mu.Unlock()
	return append([]Entry(nil), r.buf.entries...)
}
