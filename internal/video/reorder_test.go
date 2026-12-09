package video

import (
	"testing"
	"time"

	"github.com/pion/rtp"
)

func TestReorderInOrderZeroLatency(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	payload := []byte{1}
	for i := uint16(10); i < 15; i++ {
		wires, ok := o.push(mediaPkt(1, 96, i, uint32(i)*3000, payload), nil, 96)
		if !ok || len(wires) != 1 {
			t.Fatalf("seq %d wires=%d ok=%v", i, len(wires), ok)
		}
	}
	if d := o.intervalDepth.Load(); d != 0 {
		t.Fatalf("depth %d", d)
	}
	r, lost, late, _ := o.SwapReorderStats()
	if r != 0 || lost != 0 || late != 0 {
		t.Fatalf("stats r=%d lost=%d late=%d", r, lost, late)
	}
}

func TestReorderSingleSwap(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	wires, _ := o.push(mediaPkt(1, 96, 3, 3000, payload), nil, 96)
	if len(wires) != 0 {
		t.Fatal("expected buffer")
	}
	wires, _ = o.push(mediaPkt(1, 96, 2, 2000, payload), nil, 96)
	if len(wires) != 2 {
		t.Fatalf("want 2 got %d", len(wires))
	}
	assertOutSeq(t, wires[0], 2)
	assertOutSeq(t, wires[1], 3)
	r, lost, _, _ := o.SwapReorderStats()
	if r != 1 || lost != 0 {
		t.Fatalf("recovered=%d lost=%d", r, lost)
	}
}

func TestReorderRecoverBeforeDeadline(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	_, _ = o.push(mediaPkt(1, 96, 3, 3000, payload), nil, 96)
	clk.Advance(50 * time.Millisecond)
	wires, _ := o.push(mediaPkt(1, 96, 2, 2000, payload), nil, 96)
	if len(wires) != 2 {
		t.Fatalf("want recovered pair, got %d", len(wires))
	}
	r, lost, _, _ := o.SwapReorderStats()
	if r != 1 || lost != 0 {
		t.Fatalf("recovered=%d lost=%d", r, lost)
	}
}

func TestReorderDeadlineEmitsGap(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	var emitted [][]byte
	o.SetEmit(func(b []byte) { emitted = append(emitted, append([]byte(nil), b...)) })
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	_, _ = o.push(mediaPkt(1, 96, 3, 3000, payload), nil, 96)
	clk.Advance(100 * time.Millisecond)
	if len(emitted) != 1 {
		t.Fatalf("deadline emit got %d", len(emitted))
	}
	assertOutSeq(t, emitted[0], 3) // output keeps gap (seq 2 never emitted)
	_, lost, _, _ := o.SwapReorderStats()
	if lost != 1 {
		t.Fatalf("lost=%d", lost)
	}
}

func TestReorderLateDropped(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	var emitted [][]byte
	o.SetEmit(func(b []byte) { emitted = append(emitted, append([]byte(nil), b...)) })
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	_, _ = o.push(mediaPkt(1, 96, 3, 3000, payload), nil, 96)
	clk.Advance(100 * time.Millisecond)
	wires, _ := o.push(mediaPkt(1, 96, 2, 2000, payload), nil, 96)
	if len(wires) != 0 {
		t.Fatal("late retransmit must not emit")
	}
	_, _, late, _ := o.SwapReorderStats()
	if late != 1 {
		t.Fatalf("late_dropped=%d", late)
	}
}

func TestReorderMaxPacketsOverflow(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 4, clk)
	o.beginSession()
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	var overflow [][]byte
	for seq := uint16(3); seq <= 7; seq++ {
		wires, _ := o.push(mediaPkt(1, 96, seq, uint32(seq)*1000, payload), nil, 96)
		overflow = append(overflow, wires...)
	}
	if len(overflow) == 0 {
		t.Fatal("expected overflow emit via push return")
	}
	_, lost, _, _ := o.SwapReorderStats()
	if lost == 0 {
		t.Fatal("expected lost on overflow")
	}
}

func TestReorderWrapAround(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 65534, 1, payload), 1)
	wires, _ := o.push(mediaPkt(1, 96, 0, 3, payload), nil, 96)
	if len(wires) != 0 {
		t.Fatal("0 should wait for 65535")
	}
	wires, _ = o.push(mediaPkt(1, 96, 65535, 2, payload), nil, 96)
	if len(wires) != 2 {
		t.Fatalf("wrap recover got %d", len(wires))
	}
}

func TestReorderBeginSessionDiscardsBuffer(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	payload := []byte{1}
	first := mustPushN(t, o, mediaPkt(1, 96, 10, 1000, payload), 1)
	_, _ = o.push(mediaPkt(1, 96, 12, 3000, payload), nil, 96)
	o.beginSession()
	next := mustPushN(t, o, mediaPkt(2, 96, 50, 100, payload), 1)
	if next.SSRC != first.SSRC {
		t.Fatal("ssrc changed")
	}
	if next.SequenceNumber != first.SequenceNumber+1 {
		t.Fatalf("seq continuity %d %d", first.SequenceNumber, next.SequenceNumber)
	}
}

func TestReorderIndependentGapDeadlines(t *testing.T) {
	clk := newFakeClock(time.Unix(0, 0))
	o := newStreamOutputWith(100*time.Millisecond, 512, clk)
	o.beginSession()
	var emitted [][]byte
	o.SetEmit(func(b []byte) { emitted = append(emitted, append([]byte(nil), b...)) })
	payload := []byte{1}
	mustPushN(t, o, mediaPkt(1, 96, 1, 1000, payload), 1)
	// Gap A: missing 2, deadline t=100; buffer 3.
	_, _ = o.push(mediaPkt(1, 96, 3, 3000, payload), nil, 96)
	clk.Advance(60 * time.Millisecond)
	// Gap B: missing 4, deadline t=160; buffer 5. Must NOT inherit A's deadline.
	_, _ = o.push(mediaPkt(1, 96, 5, 5000, payload), nil, 96)
	clk.Advance(40 * time.Millisecond) // t=100: only gap A expires
	if len(emitted) != 1 {
		t.Fatalf("at A's deadline want emit 3 only, got %d", len(emitted))
	}
	assertOutSeq(t, emitted[0], 3)
	_, lost, _, _ := o.SwapReorderStats()
	if lost != 1 {
		t.Fatalf("only A lost, lost=%d", lost)
	}
	// B still open — recover 4 before t=160.
	clk.Advance(30 * time.Millisecond) // t=130
	wires, _ := o.push(mediaPkt(1, 96, 4, 4000, payload), nil, 96)
	if len(wires) != 2 {
		t.Fatalf("recover B want 4 then 5, got %d", len(wires))
	}
	r, lost2, _, _ := o.SwapReorderStats()
	if r != 1 || lost2 != 0 {
		t.Fatalf("B recovered=%d lost=%d", r, lost2)
	}
}

func TestReorderWindowZeroMatchesLegacy(t *testing.T) {
	o := newStreamOutputWith(0, 512, realClock{})
	o.beginSession()
	payload := []byte{1, 2}
	a := mustAccept(t, o, mediaPkt(0x1111, 102, 10, 90000, payload), nil)
	b := mustAccept(t, o, mediaPkt(0x1111, 102, 11, 93000, payload), nil)
	c := mustAccept(t, o, mediaPkt(0x1111, 102, 14, 102000, payload), nil)
	if a.SequenceNumber != 1 || b.SequenceNumber != 2 || c.SequenceNumber != 5 {
		t.Fatalf("seq %d %d %d", a.SequenceNumber, b.SequenceNumber, c.SequenceNumber)
	}
	if _, ok := o.accept(mediaPkt(0x1111, 102, 12, 96000, payload), nil, 96); ok {
		t.Fatal("backwards must drop when window=0")
	}
}

func mustPushN(t *testing.T, o *streamOutput, pkt *rtp.Packet, n int) *rtp.Packet {
	t.Helper()
	wires, ok := o.push(pkt, nil, 96)
	if !ok || len(wires) != n {
		t.Fatalf("push n=%d ok=%v got %d", n, ok, len(wires))
	}
	out := &rtp.Packet{}
	if err := out.Unmarshal(wires[0]); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertOutSeq(t *testing.T, wire []byte, want uint16) {
	t.Helper()
	var p rtp.Packet
	if err := p.Unmarshal(wire); err != nil {
		t.Fatal(err)
	}
	if p.SequenceNumber != want {
		t.Fatalf("seq=%d want=%d", p.SequenceNumber, want)
	}
}
