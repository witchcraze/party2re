package random

import (
	"crypto/rand"
	"io"
	"math/big"
)

// Source draws integers in [0,n) and reports a failed draw.
type Source interface {
	Intn(n int) (int, error)
}

type cryptoSource struct{ reader io.Reader }

// Crypto returns the crypto-backed Source. It never falls back to ordinary randomness.
func Crypto() Source {
	return cryptoSource{reader: rand.Reader}
}

// Intn returns 0 without drawing when n is not positive.
func (s cryptoSource) Intn(n int) (int, error) {
	if n <= 0 {
		return 0, nil
	}
	value, err := rand.Int(s.reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(value.Int64()), nil
}
