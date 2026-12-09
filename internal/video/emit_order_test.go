package video

import (
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
)

// Concurrent reader + deadline drains must never interleave output sequence numbers.
func TestEmitOrderStress(t *testing.T) {
	const (
		window = 2 * time.Millisecond
		total  = 400
	)
	o := newStreamOutputWith(window, 512, realClock{})
	o.beginSession()

	var mu sync.Mutex
	var seqs []uint16
	write := func(b []byte) {
		var p rtp.Packet
		if err := p.Unmarshal(b); err != nil {
			t.Errorf("unmarshal: %v", err)
			return
		}
		mu.Lock()
		seqs = append(seqs, p.SequenceNumber)
		mu.Unlock()
	}
	o.SetEmit(write)

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	payload := []byte{0x01}
	ssrc := uint32(0xC0FFEE)
	seq := uint16(1000)
	for i := 0; i < total; i++ {
		// ~15% random holes so deadlines fire while the reader keeps feeding.
		if rng.Intn(100) < 15 {
			seq++
			continue
		}
		pkt := mediaPkt(ssrc, 96, seq, uint32(seq)*3000, payload)
		seq++
		_ = o.pushEmit(pkt, nil, 96, write)
		if rng.Intn(5) == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	// Let outstanding per-gap deadlines fire and drain.
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	got := append([]uint16(nil), seqs...)
	mu.Unlock()
	if len(got) < total/4 {
		t.Fatalf("too few emitted packets: %d", len(got))
	}
	seen := make(map[uint16]struct{}, len(got))
	for i, s := range got {
		if _, dup := seen[s]; dup {
			t.Fatalf("duplicate out-seq %d at index %d", s, i)
		}
		seen[s] = struct{}{}
		if i == 0 {
			continue
		}
		delta := uint16(s - got[i-1])
		if delta == 0 || delta >= 0x8000 {
			t.Fatalf("out-of-order at %d: %d then %d", i, got[i-1], s)
		}
	}
}
