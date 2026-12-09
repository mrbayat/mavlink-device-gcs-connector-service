package video

import (
	"testing"
	"time"

	"github.com/pion/rtp"
)

func TestSeqGapCounterWrap(t *testing.T) {
	var c SeqGapCounter
	c.Observe(65534)
	c.Observe(65535)
	c.Observe(0)
	c.Observe(1)
	if c.Gaps() != 0 {
		t.Fatalf("gaps=%d", c.Gaps())
	}
	c.Observe(5) // missing 2,3,4
	if c.Gaps() != 3 {
		t.Fatalf("gaps=%d", c.Gaps())
	}
	if c.SwapGaps() != 3 || c.Gaps() != 0 {
		t.Fatal("swap")
	}
}

// seq_gaps = holes seen on INPUT; lost = holes Mission Planner still misses after recovery.
func TestSeqGapsMeansInputHolesNotLost(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	var gaps SeqGapCounter
	observe := func(pkt *rtp.Packet) {
		wires, accepted := o.push(pkt, nil, 96)
		if accepted {
			gaps.Observe(pkt.SequenceNumber)
		}
		_ = wires
	}
	payload := []byte{1}
	observe(mediaPkt(1, 96, 1, 1000, payload))
	observe(mediaPkt(1, 96, 3, 3000, payload)) // input gap: seq 2
	if gaps.Gaps() != 1 {
		t.Fatalf("seq_gaps after jump want 1 got %d", gaps.Gaps())
	}
	clk.Advance(50 * time.Millisecond)
	observe(mediaPkt(1, 96, 2, 2000, payload)) // recover
	r, lost, _, _ := o.SwapReorderStats()
	if r != 1 || lost != 0 {
		t.Fatalf("recovered=%d lost=%d", r, lost)
	}
	if gaps.Gaps() != 1 {
		t.Fatalf("seq_gaps must stay 1 after recovery, got %d (must not equal lost=%d)", gaps.Gaps(), lost)
	}
	// Second hole that expires: seq_gaps=2, lost=1, recovered=1 → seq_gaps == recovered+lost
	observe(mediaPkt(1, 96, 5, 5000, payload)) // missing 4
	if gaps.Gaps() != 2 {
		t.Fatalf("seq_gaps want 2 got %d", gaps.Gaps())
	}
	clk.Advance(100 * time.Millisecond)
	_, lost2, _, _ := o.SwapReorderStats()
	lost += lost2
	if lost != 1 {
		t.Fatalf("lost want 1 got %d", lost)
	}
	if gaps.Gaps() != r+lost {
		t.Fatalf("seq_gaps=%d want recovered+lost=%d", gaps.Gaps(), r+lost)
	}
}
