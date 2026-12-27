package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func (app *application) serve() error {
	// Declare a HTTP server
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", app.config.port),
		Handler:      app.routes(),
		IdleTimeout:  time.Minute,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		ErrorLog:     slog.NewLogLogger(app.logger.Handler(), slog.LevelError),
	}

	// Create a quit channel which carries os.Signal values.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	return app.serveServer(srv, nil, quit)
}

var serverShutdownTimeout = 30 * time.Second

func (app *application) serveServer(srv *http.Server, ln net.Listener, quit <-chan os.Signal) error {
	shutdownError := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)

	// Start a background goroutine.
	go func() {
		select {
		case <-done:
			return
		case s := <-quit:
			app.logger.Info("shutting down server", "signal", s.String())

			if app.bgCancel != nil {
				app.bgCancel()
			}

			// Create a context with a timeout.
			ctx, cancel := context.WithTimeout(context.Background(), serverShutdownTimeout)
			defer cancel()

			err := srv.Shutdown(ctx)
			if err != nil {
				shutdownError <- err
				return
			}
			app.logger.Info("completing background tasks", "addr", srv.Addr)

			// Call Wait() to block until our WaitGroup counter is zero
			app.wg.Wait()
			shutdownError <- nil
		}
	}()

	app.logger.Info("starting server", "addr", srv.Addr, "env", app.config.env)

	var err error
	if ln != nil {
		err = srv.Serve(ln)
	} else {
		err = srv.ListenAndServe()
	}
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	err = <-shutdownError
	if err != nil {
		return err
	}

	app.logger.Info("stopped server", "addr", srv.Addr)

	return nil
}
