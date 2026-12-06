package testutil_test

import (
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/testutil"
)

func TestSpyTBRecordsErrorsAndCleanups(t *testing.T) {
	spy := &testutil.SpyTB{TB: t}
	spy.Helper()
	spy.Error("plain error")
	spy.Errorf("formatted error %d", 2)
	if !slices.Equal(spy.Errors, []string{"plain error", "formatted error 2"}) {
		t.Fatalf("recorded errors = %q", spy.Errors)
	}

	ran := false
	spy.Cleanup(func() { ran = true })
	if ran || len(spy.Cleanups) != 1 {
		t.Fatalf("cleanup ran = %v, recorded callbacks = %d", ran, len(spy.Cleanups))
	}
	spy.Cleanups[0]()
	if !ran {
		t.Fatal("recorded cleanup did not run")
	}
}

func TestSpyTBFatalExitsGoroutine(t *testing.T) {
	spy := &testutil.SpyTB{TB: t}
	done := make(chan struct{})
	returned := false
	go func() {
		defer close(done)
		spy.Fatal("fatal error")
		returned = true
	}()
	<-done
	if returned || !slices.Equal(spy.Fatals, []string{"fatal error"}) {
		t.Fatalf("Fatal returned = %v, recorded fatals = %q", returned, spy.Fatals)
	}
}
