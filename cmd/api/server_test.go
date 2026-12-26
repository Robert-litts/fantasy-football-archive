package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestServeServerGracefulAndErrorShutdown(t *testing.T) {
	t.Run("graceful shutdown waits for signal and returns nil", func(t *testing.T) {
		app := newTestApplication()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		srv := &http.Server{
			Addr:    ln.Addr().String(),
			Handler: http.NewServeMux(),
		}
		quit := make(chan os.Signal, 1)
		errCh := make(chan error, 1)

		go func() {
			errCh <- app.serveServer(srv, ln, quit)
		}()

		time.Sleep(25 * time.Millisecond)
		quit <- syscall.SIGTERM

		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("serveServer returned error: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("serveServer did not shut down in time")
		}
	})

	t.Run("shutdown timeout error returns without deadlocking", func(t *testing.T) {
		origTimeout := serverShutdownTimeout
		serverShutdownTimeout = 25 * time.Millisecond
		t.Cleanup(func() { serverShutdownTimeout = origTimeout })

		app := newTestApplication()
		started := make(chan struct{})
		release := make(chan struct{})
		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				<-release
				w.WriteHeader(http.StatusOK)
			}),
		}

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		srv.Addr = ln.Addr().String()

		quit := make(chan os.Signal, 1)
		errCh := make(chan error, 1)

		go func() {
			errCh <- app.serveServer(srv, ln, quit)
		}()

		clientDone := make(chan struct{})
		go func() {
			defer close(clientDone)
			resp, reqErr := http.Get("http://" + ln.Addr().String() + "/")
			if reqErr == nil && resp != nil {
				resp.Body.Close()
			}
		}()

		<-started
		quit <- syscall.SIGTERM

		select {
		case gotErr := <-errCh:
			close(release)
			<-clientDone
			if !errors.Is(gotErr, context.DeadlineExceeded) {
				t.Fatalf("got err = %v; want context.DeadlineExceeded", gotErr)
			}
		case <-time.After(2 * time.Second):
			close(release)
			<-clientDone
			t.Fatal("shutdown error path deadlocked")
		}
	})
}
