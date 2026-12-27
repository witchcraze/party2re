package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	nethttp "net/http"
	"time"

	"github.com/witchcraze/party2re/internal/logging"
)

const (
	// requestTimeout bounds a request, including its wait for a database connection. A commit begun just
	// before it can add the database's 10-second read limit, and both must fit WriteTimeout.
	requestTimeout = 15 * time.Second
	// shutdownTimeout lets a request use its whole timeout. The stop_grace_period in the deployment
	// guide's Compose example must stay longer.
	shutdownTimeout = requestTimeout + 5*time.Second
)

func newServer(addr string, handler nethttp.Handler) *nethttp.Server {
	return &nethttp.Server{
		Addr: addr,
		Handler: nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
			defer cancel()
			handler.ServeHTTP(w, r.WithContext(ctx))
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// serve handles requests on ln and runs the scheduled work, if any, until ctx ends. It then stops
// both at once and waits up to shutdownTimeout for what is already running.
func serve(ctx context.Context, ln net.Listener, handler nethttp.Handler, work func(context.Context), logger logging.Logger) error {
	server := newServer(ln.Addr().String(), handler)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(ln) }()

	workCtx, stopWork := context.WithCancel(context.Background())
	defer stopWork()
	workDone := make(chan struct{})
	go func() {
		defer close(workDone)
		if work != nil {
			work(workCtx)
		}
	}()
	logger.Info(ctx, "server.ready", slog.String("addr", server.Addr))

	select {
	case <-ctx.Done():
		logger.Info(context.Background(), "server.shutdown.started", slog.String("reason", "signal"))
	case err := <-serverErr:
		stopWork()
		<-workDone
		return fmt.Errorf("server error: %w", err)
	}

	stopWork()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error(context.Background(), "server.shutdown.error", err)
	}
	select {
	case <-workDone:
	case <-shutdownCtx.Done():
		logger.Error(context.Background(), "server.shutdown.error", errors.New("scheduled work did not finish in time"))
	}
	logger.Info(context.Background(), "server.shutdown.completed")
	return nil
}
