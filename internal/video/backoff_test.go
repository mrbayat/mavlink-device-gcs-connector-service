package video

import (
	"testing"
	"time"
)

func TestBackoffCap(t *testing.T) {
	if backoffBase(0) != time.Second {
		t.Fatal(backoffBase(0))
	}
	if backoffBase(10) != backoffMax {
		t.Fatal(backoffBase(10))
	}
	d := backoffDelay(0, 0)
	if d != time.Duration(float64(time.Second)*0.8) {
		t.Fatal(d)
	}
	if got := backoffDelay(10, 1); got != backoffMax {
		t.Fatalf("jitter above cap: %s", got)
	}
	if got := backoffDelay(4, 1); got != backoffMax {
		t.Fatalf("cap including jitter: %s", got)
	}
}
