package video

import "sync"

// SeqGapCounter counts missing RTP sequence numbers on the INPUT path (before
// reorder recovery). A forward jump of delta counts as (delta-1) gaps. Late /
// retransmitted packets behind maxSeen do not change the count. So over a
// window: seq_gaps ≈ recovered + lost (holes seen), while lost is what the
// reorder buffer gave up on for Mission Planner.
type SeqGapCounter struct {
	mu       sync.Mutex
	havePrev bool
	maxSeen  uint16
	gaps     uint64
}

func (c *SeqGapCounter) Observe(seq uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.havePrev {
		c.maxSeen = seq
		c.havePrev = true
		return
	}
	delta := uint16(seq - c.maxSeen)
	if delta == 0 || delta >= 0x8000 {
		return
	}
	if delta > 1 {
		c.gaps += uint64(delta - 1)
	}
	c.maxSeen = seq
}

func (c *SeqGapCounter) Gaps() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gaps
}

func (c *SeqGapCounter) SwapGaps() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.gaps
	c.gaps = 0
	return n
}
