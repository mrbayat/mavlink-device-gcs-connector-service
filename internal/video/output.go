package video

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"sync/atomic"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// tsStep is one 30 fps frame at 90 kHz, added between WHEP sessions so the
// output timestamp keeps increasing.
const tsStep uint32 = 3000

// streamOutput is the process-lifetime RTP stream written to the HUD.
//
// Approved deviation from Phase 3 D3 (forward seq/ts/SSRC unchanged): Mission
// Planner and ffplay keep one RTP state for the life of the process, so a
// WHEP reconnect must not present a new SSRC or a new sequence/timestamp base.
// Within a session, input gaps are preserved. Across sessions, sequence
// continues at last+1 and timestamps move forward by tsStep.
//
// pion v4 restores RTX before ReadRTP returns: it copies the original sequence
// number into the RTP header, rewrites SSRC and payload type to the primary
// track, strips the two-byte OSN, and sets AttributeRtx*. Those packets are
// dropped so a retransmission cannot open a second sequence space. Loss stays
// a gap in the primary stream.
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

	droppedForeign atomic.Uint64
}

func newStreamOutput() *streamOutput {
	var b [4]byte
	_, _ = rand.Read(b[:])
	ssrc := binary.BigEndian.Uint32(b[:])
	if ssrc == 0 {
		ssrc = 1
	}
	return &streamOutput{ssrc: ssrc}
}

func (o *streamOutput) SSRC() uint32 { return o.ssrc }

func (o *streamOutput) SwapDropped() uint64 { return o.droppedForeign.Swap(0) }

// beginSession clears per-session input state. Output SSRC and the last
// emitted sequence and timestamp stay.
func (o *streamOutput) beginSession() {
	o.mu.Lock()
	o.haveIn = false
	o.primarySSRC = 0
	o.primaryPT = 0
	o.mu.Unlock()
}

func (o *streamOutput) accept(pkt *rtp.Packet, attr interceptor.Attributes, pt uint8) ([]byte, bool) {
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
	if o.haveIn {
		delta := uint16(pkt.SequenceNumber - o.lastInSeq)
		// Duplicate or backwards sequence numbers are dropped. A NACK
		// retransmission and a reordered packet both arrive behind the latest
		// sequence, so loss recovery is not effective on this UDP output. A
		// bounded reorder buffer is a known follow-up, to be decided after the
		// first real-internet test.
		if delta == 0 || delta >= 0x8000 {
			return nil, false
		}
	} else if !o.started {
		o.seqOffset = 1 - pkt.SequenceNumber
		o.tsOffset = tsStep - pkt.Timestamp
		o.started = true
	} else {
		o.seqOffset = (o.lastOutSeq + 1) - pkt.SequenceNumber
		o.tsOffset = (o.lastOutTS + tsStep) - pkt.Timestamp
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
