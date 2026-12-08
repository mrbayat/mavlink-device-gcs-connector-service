package video

// SeqGapCounter counts missing RTP sequence numbers across a 16-bit space.
type SeqGapCounter struct {
	havePrev bool
	prev     uint16
	gaps     uint64
}

func (c *SeqGapCounter) Observe(seq uint16) {
	if !c.havePrev {
		c.prev = seq
		c.havePrev = true
		return
	}
	expected := c.prev + 1
	if seq != expected {
		// number of missing packets in (prev, seq)
		missing := uint16(seq - expected)
		c.gaps += uint64(missing)
	}
	c.prev = seq
}

func (c *SeqGapCounter) Gaps() uint64 { return c.gaps }

func (c *SeqGapCounter) SwapGaps() uint64 {
	n := c.gaps
	c.gaps = 0
	return n
}
