package video

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// tsStep is one 30 fps frame at 90 kHz, added between WHEP sessions so the
// output timestamp keeps increasing.
const tsStep uint32 = 3000

const (
	defaultReorderWindow     = 100 * time.Millisecond
	defaultReorderMaxPackets = 512
	maxReorderWindow         = 500 * time.Millisecond
)

// streamOutput is the process-lifetime RTP stream written to the HUD.
type streamOutput struct {
	mu          sync.Mutex
	ssrc        uint32
	started     bool
	haveIn      bool
	primarySSRC uint32
	primaryPT   uint8
	lastInSeq   uint16
	seqOffset   uint16
	tsOffset    uint32
	lastOutSeq  uint16
	lastOutTS   uint32

	reorderWindow time.Duration
	reorderMax    int
	clk           clock
	emitFn        func([]byte)
	// emitMu serialises "assign output seq under o.mu" + "write UDP" across the
	// track reader and the deadline timer so Mission Planner never sees
	// interleaved sequence numbers.
	emitMu sync.Mutex

	haveExpected bool
	expectedExt  uint64
	lastEmitExt  uint64
	haveEmit     bool
	buf          map[uint64]*rtp.Packet
	// gapDeadline[missingExt] = detection time + reorder_window (per missing seq).
	gapDeadline map[uint64]time.Time
	timer       clockTimer

	droppedForeign atomic.Uint64
	recovered      atomic.Uint64
	lost           atomic.Uint64
	lateDropped    atomic.Uint64
	intervalDepth  atomic.Uint64
}

func newStreamOutput() *streamOutput {
	return newStreamOutputWith(defaultReorderWindow, defaultReorderMaxPackets, realClock{})
}

func newStreamOutputWith(window time.Duration, maxPackets int, clk clock) *streamOutput {
	var b [4]byte
	_, _ = rand.Read(b[:])
	ssrc := binary.BigEndian.Uint32(b[:])
	if ssrc == 0 {
		ssrc = 1
	}
	if maxPackets <= 0 {
		maxPackets = defaultReorderMaxPackets
	}
	if clk == nil {
		clk = realClock{}
	}
	return &streamOutput{
		ssrc:          ssrc,
		reorderWindow: window,
		reorderMax:    maxPackets,
		clk:           clk,
		buf:           make(map[uint64]*rtp.Packet),
		gapDeadline:   make(map[uint64]time.Time),
	}
}

func (o *streamOutput) SSRC() uint32 { return o.ssrc }

func (o *streamOutput) SetEmit(fn func([]byte)) {
	o.mu.Lock()
	o.emitFn = fn
	o.mu.Unlock()
}

// pushEmit runs push and writes the resulting wires under emitMu so a concurrent
// deadline drain cannot interleave UDP packets with a different out-seq batch.
func (o *streamOutput) pushEmit(pkt *rtp.Packet, attr interceptor.Attributes, pt uint8, write func([]byte)) bool {
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	wires, ok := o.push(pkt, attr, pt)
	for _, w := range wires {
		if write != nil {
			write(w)
		}
	}
	return ok
}

func (o *streamOutput) SwapDropped() uint64 { return o.droppedForeign.Swap(0) }

func (o *streamOutput) SwapReorderStats() (recovered, lost, lateDropped, maxDepth uint64) {
	return o.recovered.Swap(0), o.lost.Swap(0), o.lateDropped.Swap(0), o.intervalDepth.Swap(0)
}

func (o *streamOutput) beginSession() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stopTimerLocked()
	o.haveIn = false
	o.primarySSRC = 0
	o.primaryPT = 0
	o.haveExpected = false
	o.expectedExt = 0
	o.haveEmit = false
	o.lastEmitExt = 0
	clear(o.buf)
	clear(o.gapDeadline)
}

func (o *streamOutput) push(pkt *rtp.Packet, attr interceptor.Attributes, pt uint8) (wires [][]byte, accepted bool) {
	if pkt == nil || isRTX(attr) || len(pkt.Payload) == 0 {
		return nil, false
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.primarySSRC == 0 {
		o.primarySSRC = pkt.SSRC
		o.primaryPT = pkt.PayloadType
	}
	if pkt.SSRC != o.primarySSRC {
		o.droppedForeign.Add(1)
		return nil, false
	}
	if pkt.PayloadType != o.primaryPT {
		return nil, false
	}

	if o.reorderWindow <= 0 {
		if wire, ok := o.mapLocked(pkt, pt); ok {
			return [][]byte{wire}, true
		}
		return nil, true
	}
	return o.reorderPushLocked(pkt, pt), true
}

func (o *streamOutput) accept(pkt *rtp.Packet, attr interceptor.Attributes, pt uint8) ([]byte, bool) {
	wires, _ := o.push(pkt, attr, pt)
	if len(wires) == 0 {
		return nil, false
	}
	return wires[0], true
}

func (o *streamOutput) reorderPushLocked(pkt *rtp.Packet, pt uint8) [][]byte {
	var ext uint64
	if !o.haveExpected {
		ext = uint64(pkt.SequenceNumber)
		o.haveExpected = true
		o.expectedExt = ext
	} else {
		ext = unwrapSeq(o.expectedExt, pkt.SequenceNumber)
	}

	if o.haveEmit && ext <= o.lastEmitExt {
		o.lateDropped.Add(1)
		return nil
	}
	if ext < o.expectedExt {
		o.lateDropped.Add(1)
		return nil
	}

	if ext == o.expectedExt {
		_, fillingGap := o.gapDeadline[ext]
		var out [][]byte
		if wire, ok := o.mapLocked(pkt, pt); ok {
			out = append(out, wire)
		}
		o.noteEmittedLocked(ext)
		if fillingGap {
			o.recovered.Add(1)
			delete(o.gapDeadline, ext)
		}
		o.expectedExt++
		out = append(out, o.drainContiguousLocked(pt)...)
		o.armEarliestLocked()
		return out
	}

	// Ahead of expected: register per-seq deadlines for the hole, buffer this packet.
	o.noteMissingLocked(o.expectedExt, ext)
	if _, exists := o.buf[ext]; !exists {
		o.buf[ext] = clonePacket(pkt)
		o.noteDepthLocked()
	}
	var overflow [][]byte
	for len(o.buf) > o.reorderMax {
		batch := o.expireDueLocked(pt, true)
		overflow = append(overflow, batch...)
		if len(o.buf) > o.reorderMax {
			overflow = append(overflow, o.loseExpectedLocked(pt, true)...)
		}
	}
	o.armEarliestLocked()
	return overflow
}

func (o *streamOutput) noteMissingLocked(from, to uint64) {
	now := o.clk.Now()
	for m := from; m < to; m++ {
		if _, ok := o.gapDeadline[m]; ok {
			continue
		}
		dl := now.Add(o.reorderWindow)
		o.gapDeadline[m] = dl
	}
}

func (o *streamOutput) drainContiguousLocked(pt uint8) [][]byte {
	var out [][]byte
	for {
		held, ok := o.buf[o.expectedExt]
		if !ok {
			break
		}
		delete(o.buf, o.expectedExt)
		// Buffered ahead packets are not "recovered" — only a filled hole is.
		if wire, ok := o.mapLocked(held, pt); ok {
			out = append(out, wire)
		}
		o.noteEmittedLocked(o.expectedExt)
		delete(o.gapDeadline, o.expectedExt)
		o.expectedExt++
	}
	return out
}

// expireDueLocked expires missing packets at expectedExt whose deadline has passed.
// forceOldest expires the current expected hole even if its deadline remains (overflow).
func (o *streamOutput) expireDueLocked(pt uint8, forceOldest bool) [][]byte {
	var out [][]byte
	now := o.clk.Now()
	for {
		dl, pending := o.gapDeadline[o.expectedExt]
		if !pending {
			// Expected is not a tracked gap — try drain.
			out = append(out, o.drainContiguousLocked(pt)...)
			if _, ok := o.buf[o.expectedExt]; !ok {
				break
			}
			continue
		}
		if !forceOldest && now.Before(dl) {
			break
		}
		early := forceOldest && now.Before(dl)
		out = append(out, o.loseExpectedLocked(pt, early)...)
		forceOldest = false
		now = o.clk.Now()
	}
	return out
}

func (o *streamOutput) loseExpectedLocked(pt uint8, _ bool) [][]byte {
	ext := o.expectedExt
	o.lost.Add(1)
	delete(o.gapDeadline, ext)
	delete(o.buf, ext) // shouldn't be present
	o.expectedExt++
	return o.drainContiguousLocked(pt)
}

func (o *streamOutput) armEarliestLocked() {
	o.stopTimerLocked()
	if len(o.gapDeadline) == 0 {
		return
	}
	var earliest time.Time
	for _, dl := range o.gapDeadline {
		if earliest.IsZero() || dl.Before(earliest) {
			earliest = dl
		}
	}
	d := earliest.Sub(o.clk.Now())
	if d < 0 {
		d = 0
	}
	o.timer = o.clk.AfterFunc(d, o.onDeadline)
}

func (o *streamOutput) onDeadline() {
	// emitMu before o.mu — same order as pushEmit — then assign seq + write as one batch.
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	o.mu.Lock()
	pt := o.primaryPT
	if pt == 0 {
		pt = 96
	}
	wires := o.expireDueLocked(pt, false)
	o.armEarliestLocked()
	fn := o.emitFn
	o.mu.Unlock()
	for _, w := range wires {
		if fn != nil {
			fn(w)
		}
	}
}

func (o *streamOutput) noteEmittedLocked(ext uint64) {
	o.haveEmit = true
	o.lastEmitExt = ext
}

func (o *streamOutput) noteDepthLocked() {
	d := uint64(len(o.buf))
	for {
		cur := o.intervalDepth.Load()
		if d <= cur || o.intervalDepth.CompareAndSwap(cur, d) {
			break
		}
	}
}

func (o *streamOutput) stopTimerLocked() {
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
}

func (o *streamOutput) mapLocked(pkt *rtp.Packet, pt uint8) ([]byte, bool) {
	if o.reorderWindow <= 0 && o.haveIn {
		delta := uint16(pkt.SequenceNumber - o.lastInSeq)
		if delta == 0 || delta >= 0x8000 {
			return nil, false
		}
	}

	if !o.haveIn {
		if !o.started {
			o.seqOffset = 1 - pkt.SequenceNumber
			o.tsOffset = tsStep - pkt.Timestamp
			o.started = true
		} else {
			o.seqOffset = (o.lastOutSeq + 1) - pkt.SequenceNumber
			o.tsOffset = (o.lastOutTS + tsStep) - pkt.Timestamp
		}
	}
	o.haveIn = true

	outSeq := pkt.SequenceNumber + o.seqOffset
	outTS := pkt.Timestamp + o.tsOffset
	out := &rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			Marker:         pkt.Marker,
			PayloadType:    pt,
			SequenceNumber: outSeq,
			Timestamp:      outTS,
			SSRC:           o.ssrc,
		},
		Payload: pkt.Payload,
	}
	wire, err := out.Marshal()
	if err != nil {
		return nil, false
	}
	o.lastInSeq = pkt.SequenceNumber
	o.lastOutSeq = outSeq
	o.lastOutTS = outTS
	return wire, true
}

func unwrapSeq(ref uint64, seq uint16) uint64 {
	base := ref &^ 0xffff
	cand := base + uint64(seq)
	if int64(cand-ref) > 0x8000 {
		cand -= 0x10000
	} else if int64(ref-cand) > 0x8000 {
		cand += 0x10000
	}
	return cand
}

func clonePacket(pkt *rtp.Packet) *rtp.Packet {
	cp := *pkt
	if pkt.Payload != nil {
		cp.Payload = append([]byte(nil), pkt.Payload...)
	}
	return &cp
}

func isRTX(attr interceptor.Attributes) bool {
	if attr == nil {
		return false
	}
	if _, ok := attr.Get(webrtc.AttributeRtxSsrc).(uint32); ok {
		return true
	}
	if _, ok := attr.Get(webrtc.AttributeRtxSequenceNumber).(uint16); ok {
		return true
	}
	if _, ok := attr.Get(webrtc.AttributeRtxPayloadType).(byte); ok {
		return true
	}
	return false
}
