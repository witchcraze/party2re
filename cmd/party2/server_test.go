package main

import (
	"context"
	"io"
	"net"
	nethttp "net/http"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/logging"
)

func TestServeFinishesRunningWorkBeforeReturning(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	inRequest, inWork, stopping, release := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		close(inRequest)
		<-release
		_, _ = io.WriteString(w, "finished")
	})
	workFinished := false
	work := func(ctx context.Context) {
		close(inWork)
		<-ctx.Done()
		close(stopping) // told to stop while the request is still running
		<-release
		workFinished = true
	}
	ctx, signal := context.WithCancel(context.Background())
	defer signal()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, ln, handler, work, logging.Nop()) }()

	body := make(chan string, 1)
	go func() {
		res, err := nethttp.Get("http://" + ln.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer res.Body.Close()
		got, _ := io.ReadAll(res.Body)
		body <- string(got)
	}()
	wait := func(c <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-c:
		case err := <-served:
			t.Fatalf("serve returned before %s: %v", what, err)
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s", what)
		}
	}
	wait(inRequest, "request")
	wait(inWork, "scheduled work")
	signal()
	wait(stopping, "stop of the scheduled work")
	close(release)
	select {
	case err := <-served:
		if err != nil || !workFinished {
			t.Fatalf("serve = %v, work finished = %t", err, workFinished)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return")
	}
	if got := <-body; got != "finished" {
		t.Fatalf("running request got %q", got)
	}
	if shutdownTimeout <= requestTimeout {
		t.Fatalf("shutdown waits %v, less than a request may take (%v)", shutdownTimeout, requestTimeout)
	}
}
