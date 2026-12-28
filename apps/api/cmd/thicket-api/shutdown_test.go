package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// A long job must not use up the time of running requests, and the API must
// not take new ones while the job finishes.
func TestShutdownStopsTheAPIWhileJobsFinish(t *testing.T) {
	inRequest, finishRequest := make(chan struct{}), make(chan struct{})
	srv := &http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(inRequest)
			<-finishRequest
			_, _ = io.WriteString(w, "done")
		}),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()

	body := make(chan string, 1)
	go func() {
		res, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		body <- string(b)
	}()
	<-inRequest

	finishJob := make(chan struct{})
	stopped := make(chan error, 1)
	go func() {
		stopped <- shutdown(srv, func(ctx context.Context) error {
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 25*time.Second {
				t.Errorf("jobs must finish by %v, want about 30 s", deadline)
			}
			<-finishJob
			return nil
		})
	}()

	refused := false
	for end := time.Now().Add(2 * time.Second); !refused && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		conn, err := net.Dial("tcp", ln.Addr().String())
		if err == nil {
			_ = conn.Close()
		}
		refused = err != nil
	}
	if !refused {
		t.Error("the API still accepts connections while a job finishes")
	}
	close(finishRequest)
	if got := <-body; got != "done" {
		t.Errorf("running request got %q", got)
	}
	close(finishJob)
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}
