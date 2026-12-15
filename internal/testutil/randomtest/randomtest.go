package randomtest

import (
	"math/rand/v2"
	"sync"

	"github.com/witchcraze/party2re/internal/core/random"
)

// deterministicGenerator provides reproducible pseudo-random numbers backed by a mutex-guarded PCG source.
type deterministicGenerator struct {
	mu  sync.Mutex
	rng *rand.Rand
}

// NewDeterministic creates a thread-safe deterministic Generator seeded with the given value.
func NewDeterministic(seed uint64) random.Generator {
	return &deterministicGenerator{
		rng: rand.New(rand.NewPCG(seed, seed^0x5DEECE66D)),
	}
}

func (g *deterministicGenerator) Intn(n int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rng.IntN(n)
}

func (g *deterministicGenerator) IntN(n int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rng.IntN(n)
}

func (g *deterministicGenerator) Float64() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rng.Float64()
}
