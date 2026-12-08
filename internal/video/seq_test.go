package video

import "testing"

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
