package testutil

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// ConcurrencyStressConfig defines configuration for concurrent stress execution.
type ConcurrencyStressConfig struct {
	Workers      int
	OpsPerWorker int
}

// GetStressConfig returns the default stress configuration based on the PARTY2_STRESS_ENABLED env variable.
// When PARTY2_STRESS_ENABLED == "1", it returns 50 workers and 20 ops per worker.
// Otherwise, it returns 15 workers and 10 ops per worker for fast execution during make check and CI.
func GetStressConfig() ConcurrencyStressConfig {
	if os.Getenv("PARTY2_STRESS_ENABLED") == "1" {
		return ConcurrencyStressConfig{Workers: 50, OpsPerWorker: 20}
	}
	return ConcurrencyStressConfig{Workers: 15, OpsPerWorker: 10}
}

// ConcurrencyStressResult tracks aggregated metrics from a concurrent stress test run.
type ConcurrencyStressResult struct {
	TotalOps  int64
	Successes int64
	Failures  int64
	Deadlocks int64
	Duration  time.Duration
}

// IsDeadlockError reports database lock failures and context deadlines.
func IsDeadlockError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number == 1213 || mysqlErr.Number == 1205
	}
	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "deadlock") ||
		strings.Contains(errStr, "lock wait timeout")
}

// RunConcurrentStressTest runs an operation across multiple concurrent worker goroutines with barrier start.
// SQL lock failures and context deadlines fail the test. Other worker failures are counted in the result.
func RunConcurrentStressTest(
	t *testing.T,
	cfg ConcurrencyStressConfig,
	workerFn func(workerID int, op int) error,
) ConcurrencyStressResult {
	t.Helper()

	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}
	if cfg.OpsPerWorker <= 0 {
		cfg.OpsPerWorker = 1
	}

	var res ConcurrencyStressResult
	res.TotalOps = int64(cfg.Workers * cfg.OpsPerWorker)

	type workerErrorSample struct {
		worker int
		op     int
		err    error
	}

	var failureSample, lockSample, deadlineSample workerErrorSample
	var deadlineFailures int64

	var start sync.WaitGroup
	var done sync.WaitGroup
	start.Add(1)
	done.Add(cfg.Workers)

	for w := 0; w < cfg.Workers; w++ {
		go func(workerID int) {
			defer done.Done()
			start.Wait()

			for op := 0; op < cfg.OpsPerWorker; op++ {
				err := workerFn(workerID, op)
				if err == nil {
					atomic.AddInt64(&res.Successes, 1)
					continue
				}

				count, sample := &res.Failures, &failureSample
				switch {
				case errors.Is(err, context.DeadlineExceeded):
					count, sample = &deadlineFailures, &deadlineSample
				case IsDeadlockError(err):
					count, sample = &res.Deadlocks, &lockSample
				}
				if atomic.AddInt64(count, 1) == 1 {
					*sample = workerErrorSample{worker: workerID, op: op, err: err}
				}
			}
		}(w)
	}

	startTime := time.Now()
	start.Done()
	done.Wait()
	res.Duration = time.Since(startTime)

	if failureSample.err != nil {
		t.Logf("concurrent stress worker failure sample (worker=%d, op=%d): %v", failureSample.worker, failureSample.op, failureSample.err)
	}
	if lockSample.err != nil {
		t.Logf("concurrent stress SQL lock failure sample (worker=%d, op=%d): %v", lockSample.worker, lockSample.op, lockSample.err)
	}
	if deadlineSample.err != nil {
		t.Logf("concurrent stress context deadline sample (worker=%d, op=%d): %v", deadlineSample.worker, deadlineSample.op, deadlineSample.err)
	}

	if deadlineFailures > 0 || res.Deadlocks > 0 {
		t.Fatalf("concurrent stress test failed: context deadlines = %d, SQL lock failures = %d, other failures = %d", deadlineFailures, res.Deadlocks, res.Failures)
	}

	return res
}

// RunRace runs N operations concurrently with a synchronized starting barrier.
// It releases all goroutines simultaneously to maximize contention.
func RunRace(fns ...func() error) []error {
	n := len(fns)
	if n == 0 {
		return nil
	}
	errs := make([]error, n)
	var start sync.WaitGroup
	var done sync.WaitGroup
	start.Add(1)
	done.Add(n)

	for i, fn := range fns {
		go func(idx int, target func() error) {
			defer done.Done()
			start.Wait()
			if target != nil {
				errs[idx] = target()
			}
		}(i, fn)
	}

	start.Done()
	done.Wait()
	return errs
}

// RunRace2 runs exactly 2 operations concurrently with a synchronized starting barrier.
func RunRace2(fn1 func() error, fn2 func() error) (error, error) {
	errs := RunRace(fn1, fn2)
	return errs[0], errs[1]
}

// Must returns the value of a constructor call that a test expects to succeed.
func Must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
