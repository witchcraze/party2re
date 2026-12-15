package random

import "math/rand/v2"

// Generator defines random number generation operations.
type Generator interface {
	Intn(n int) int
	IntN(n int) int
	Float64() float64
}

// defaultGenerator delegates directly to concurrency-safe math/rand/v2 functions.
type defaultGenerator struct{}

func (defaultGenerator) Intn(n int) int {
	return rand.IntN(n)
}

func (defaultGenerator) IntN(n int) int {
	return rand.IntN(n)
}

func (defaultGenerator) Float64() float64 {
	return rand.Float64()
}

// Default returns the default global concurrency-safe random generator.
func Default() Generator {
	return defaultGenerator{}
}

// Intn returns a non-negative pseudo-random number in the half-open interval [0,n) using the default generator.
func Intn(n int) int {
	return rand.IntN(n)
}

// Float64 returns a pseudo-random number in the half-open interval [0.0,1.0) using the default generator.
func Float64() float64 {
	return rand.Float64()
}
