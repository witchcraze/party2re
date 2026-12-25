package random

import (
	"bytes"
	"errors"
	"testing"
	"testing/iotest"
)

func TestCryptoSourceEndpoints(t *testing.T) {
	for _, tc := range []struct{ bound, raw, want int }{{20, 0, 0}, {20, 19, 19}, {1, 0, 0}} {
		got, err := cryptoSource{reader: bytes.NewReader([]byte{byte(tc.raw)})}.Intn(tc.bound)
		if err != nil || got != tc.want {
			t.Errorf("Intn(%d) = %d, %v; want %d", tc.bound, got, err, tc.want)
		}
	}
}

func TestCryptoSourceReportsReaderFailure(t *testing.T) {
	failure := errors.New("entropy unavailable")
	source := cryptoSource{reader: iotest.ErrReader(failure)}
	if _, err := source.Intn(20); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want %v", err, failure)
	}
	for _, bound := range []int{0, -1} {
		if got, err := source.Intn(bound); got != 0 || err != nil {
			t.Errorf("Intn(%d) = %d, %v; want 0 without a draw", bound, got, err)
		}
	}
}

func TestCryptoStaysInBounds(t *testing.T) {
	for range 1000 {
		if got, err := Crypto().Intn(3); err != nil || got < 0 || got >= 3 {
			t.Fatalf("Intn(3) = %d, %v", got, err)
		}
	}
}
