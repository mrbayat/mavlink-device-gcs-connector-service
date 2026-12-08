package video

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

const (
	backoffStart  = time.Second
	backoffMax    = 15 * time.Second
	backoffJitter = 0.20
	backoffReset  = 30 * time.Second
)

func backoffBase(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	d := backoffStart
	for i := 0; i < attempt; i++ {
		if d >= backoffMax/2 {
			return backoffMax
		}
		d *= 2
	}
	if d > backoffMax {
		return backoffMax
	}
	return d
}

func backoffDelay(attempt int, u float64) time.Duration {
	if u < 0 {
		u = 0
	}
	if u > 1 {
		u = 1
	}
	base := backoffBase(attempt)
	factor := (1 - backoffJitter) + (2 * backoffJitter * u)
	d := time.Duration(float64(base) * factor)
	if d > backoffMax {
		return backoffMax
	}
	return d
}

func randUnit() float64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0.5
	}
	return float64(binary.BigEndian.Uint64(b[:])) / float64(^uint64(0))
}
