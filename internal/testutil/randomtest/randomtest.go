package randomtest

import (
	"fmt"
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

func (g *deterministicGenerator) Float64() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rng.Float64()
}

// Sequence is a random.Source that returns Draws in order, then Err, or 0 when Err is nil.
// It records the bound of every request in Bounds. It is not safe for concurrent use.
type Sequence struct {
	Draws  []int
	Err    error
	Bounds []int
}

// Intn rejects a scripted draw outside [0,n), so a misaligned script fails the caller.
func (s *Sequence) Intn(n int) (int, error) {
	s.Bounds = append(s.Bounds, n)
	i := len(s.Bounds) - 1
	if i >= len(s.Draws) {
		return 0, s.Err
	}
	if draw := s.Draws[i]; draw >= 0 && draw < n {
		return draw, nil
	}
	return 0, fmt.Errorf("scripted draw %d = %d is outside [0,%d)", i, s.Draws[i], n)
}
