package randomtest_test

import (
	"sync"
	"testing"

	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

func TestDeterministicGenerator_Reproducibility(t *testing.T) {
	gen1 := randomtest.NewDeterministic(12345)
	gen2 := randomtest.NewDeterministic(12345)

	for i := 0; i < 50; i++ {
		v1 := gen1.Intn(100)
		v2 := gen2.Intn(100)
		if v1 != v2 {
			t.Fatalf("step %d: gen1=%d != gen2=%d for same seed", i, v1, v2)
		}

		f1 := gen1.Float64()
		f2 := gen2.Float64()
		if f1 != f2 {
			t.Fatalf("step %d: gen1 float=%f != gen2 float=%f for same seed", i, f1, f2)
		}
	}
}

func TestDeterministicGenerator_DifferentSeeds(t *testing.T) {
	gen1 := randomtest.NewDeterministic(111)
	gen2 := randomtest.NewDeterministic(999)

	identical := true
	for i := 0; i < 20; i++ {
		if gen1.Intn(1000000) != gen2.Intn(1000000) {
			identical = false
			break
		}
	}
	if identical {
		t.Fatal("expected different seeds to produce different sequences")
	}
}

func TestDeterministicGenerator_Concurrency(t *testing.T) {
	gen := randomtest.NewDeterministic(42)
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = gen.Intn(100)
				_ = gen.IntN(100)
				_ = gen.Float64()
			}
		}()
	}
	wg.Wait()
}
