// Package main is the Thicket PDF export sidecar (plan M6-T03, ADR-0012):
// a tiny HTTP server that converts Markdown (with its asset files) to PDF
// through pandoc with the Typst engine. The api calls it over HTTP when
// THICKET_EXPORT_URL is set; no Thicket code, database or network access
// beyond the request lives here.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// listenAddr is THICKET_EXPORT_LISTEN (CFG§1.3, default ":8090").
const listenAddr = "THICKET_EXPORT_LISTEN"

// timeoutSeconds is THICKET_EXPORT_TIMEOUT_SECONDS (CFG§1.3, default 120).
const timeoutSeconds = "THICKET_EXPORT_TIMEOUT_SECONDS"

const defaultTimeout = 120

func main() {
	if err := serve(); err != nil {
		slog.Error("export sidecar", "err", err)
		os.Exit(1)
	}
}

func serve() error {
	addr := getenv(listenAddr, ":8090")
	timeout, err := envTimeout()
	if err != nil {
		return err
	}

	filterPath, err := writeFilterFile()
	if err != nil {
		return fmt.Errorf("pandoc filter: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	})
	mux.Handle("POST /convert", &convertHandler{timeout: timeout, filterPath: filterPath})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		slog.Info("export sidecar listening", "addr", addr, "timeout_seconds", timeout.Seconds())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

func envTimeout() (time.Duration, error) {
	raw := getenv(timeoutSeconds, "")
	if raw == "" {
		return defaultTimeout * time.Second, nil
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 1 {
		return 0, fmt.Errorf("%s must be a positive number of seconds, got %q", timeoutSeconds, raw)
	}
	return time.Duration(seconds) * time.Second, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
