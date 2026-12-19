package random_test

import (
	"sync"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestDefaultGenerator(t *testing.T) {
	gen := random.Default()
	for i := 0; i < 100; i++ {
		val := gen.Intn(10)
		if val < 0 || val >= 10 {
			t.Fatalf("Intn(10) returned out of bounds: %d", val)
		}
		valN := gen.IntN(10)
		if valN < 0 || valN >= 10 {
			t.Fatalf("IntN(10) returned out of bounds: %d", valN)
		}
		f := gen.Float64()
		if f < 0.0 || f >= 1.0 {
			t.Fatalf("Float64() returned out of bounds: %f", f)
		}
	}

	// Package-level helpers
	val := random.Intn(5)
	if val < 0 || val >= 5 {
		t.Fatalf("random.Intn(5) out of bounds: %d", val)
	}
	f := random.Float64()
	if f < 0.0 || f >= 1.0 {
		t.Fatalf("random.Float64() out of bounds: %f", f)
	}
}

func TestConcurrency(t *testing.T) {
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = random.Intn(100)
				_ = random.Float64()
			}
		}()
	}
	wg.Wait()
}
