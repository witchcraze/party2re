package testutil

import (
	"fmt"
	"runtime"
	"testing"
)

// SpyTB records helper failures and cleanup callbacks for assertions by the test.
type SpyTB struct {
	testing.TB
	Errors   []string
	Fatals   []string
	Cleanups []func()
}

func (s *SpyTB) Helper() {}

func (s *SpyTB) Error(args ...any) {
	s.Errors = append(s.Errors, fmt.Sprint(args...))
}

func (s *SpyTB) Errorf(format string, args ...any) {
	s.Errors = append(s.Errors, fmt.Sprintf(format, args...))
}

func (s *SpyTB) Fatal(args ...any) {
	s.Fatals = append(s.Fatals, fmt.Sprint(args...))
	runtime.Goexit()
}

func (s *SpyTB) Cleanup(fn func()) {
	s.Cleanups = append(s.Cleanups, fn)
}
