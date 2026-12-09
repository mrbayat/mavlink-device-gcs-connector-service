package video

import (
	"testing"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

func mediaPkt(ssrc uint32, pt uint8, seq uint16, ts uint32, payload []byte) *rtp.Packet {
	return &rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			Marker:         true,
			PayloadType:    pt,
			SequenceNumber: seq,
			Timestamp:      ts,
			SSRC:           ssrc,
		},
		Payload: payload,
	}
}

func mustAccept(t *testing.T, o *streamOutput, pkt *rtp.Packet, attr interceptor.Attributes) *rtp.Packet {
	t.Helper()
	wire, ok := o.accept(pkt, attr, 96)
	if !ok {
		t.Fatal("expected forward")
	}
	out := &rtp.Packet{}
	if err := out.Unmarshal(wire); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOutputPreservesGapsAndDropsForeign(t *testing.T) {
	o := newStreamOutputWith(0, 512, realClock{})
	o.beginSession()
	payload := []byte{0x01, 0x02, 0x03, 0x04}

	a := mustAccept(t, o, mediaPkt(0x1111, 102, 10, 90000, payload), nil)
	b := mustAccept(t, o, mediaPkt(0x1111, 102, 11, 93000, payload), nil)
	c := mustAccept(t, o, mediaPkt(0x1111, 102, 14, 102000, payload), nil)
	if a.SSRC != b.SSRC || b.SSRC != c.SSRC || a.SSRC != o.SSRC() {
		t.Fatalf("ssrc %x %x %x", a.SSRC, b.SSRC, c.SSRC)
	}
	if a.SequenceNumber != 1 || b.SequenceNumber != 2 || c.SequenceNumber != 5 {
		t.Fatalf("seq %d %d %d", a.SequenceNumber, b.SequenceNumber, c.SequenceNumber)
	}
	if a.Timestamp != tsStep || b.Timestamp != tsStep+3000 || c.Timestamp != tsStep+12000 {
		t.Fatalf("ts %d %d %d", a.Timestamp, b.Timestamp, c.Timestamp)
	}
	if !c.Marker || len(c.Payload) != 4 || c.PayloadType != 96 {
		t.Fatalf("header %+v payload %x", c.Header, c.Payload)
	}

	if _, ok := o.accept(mediaPkt(0x2222, 102, 1, 1, payload), nil, 96); ok {
		t.Fatal("foreign ssrc forwarded")
	}
	if o.droppedForeign.Load() != 1 {
		t.Fatal(o.droppedForeign.Load())
	}
	attr := interceptor.Attributes{}
	attr.Set(webrtc.AttributeRtxSsrc, uint32(0x9999))
	attr.Set(webrtc.AttributeRtxSequenceNumber, uint16(50))
	attr.Set(webrtc.AttributeRtxPayloadType, byte(97))
	if _, ok := o.accept(mediaPkt(0x1111, 102, 15, 105000, []byte{0xDE, 0xAD}), attr, 96); ok {
		t.Fatal("rtx forwarded")
	}
	if _, ok := o.accept(mediaPkt(0x1111, 102, 15, 105000, nil), nil, 96); ok {
		t.Fatal("empty payload forwarded")
	}
	if _, ok := o.accept(mediaPkt(0x1111, 103, 15, 105000, payload), nil, 96); ok {
		t.Fatal("other payload type forwarded")
	}

	next := mustAccept(t, o, mediaPkt(0x1111, 102, 15, 105000, payload), nil)
	if next.SequenceNumber != 6 {
		t.Fatalf("seq after drops %d", next.SequenceNumber)
	}
}

func TestOutputContinuousAcrossSessions(t *testing.T) {
	o := newStreamOutputWith(0, 512, realClock{})
	o.beginSession()
	payload := []byte{0x01}
	first := mustAccept(t, o, mediaPkt(0xAAAA, 96, 1000, 500000, payload), nil)
	second := mustAccept(t, o, mediaPkt(0xAAAA, 96, 1001, 503000, payload), nil)

	o.beginSession()
	next := mustAccept(t, o, mediaPkt(0xBBBB, 96, 40000, 100, payload), nil)
	if next.SSRC != first.SSRC {
		t.Fatalf("ssrc changed %x %x", first.SSRC, next.SSRC)
	}
	if next.SequenceNumber != second.SequenceNumber+1 {
		t.Fatalf("seq jump %d -> %d", second.SequenceNumber, next.SequenceNumber)
	}
	if int32(next.Timestamp-second.Timestamp) <= 0 {
		t.Fatalf("ts went backwards %d -> %d", second.Timestamp, next.Timestamp)
	}
	following := mustAccept(t, o, mediaPkt(0xBBBB, 96, 40002, 6100, payload), nil)
	if following.SequenceNumber != next.SequenceNumber+2 {
		t.Fatalf("gap not preserved %d %d", next.SequenceNumber, following.SequenceNumber)
	}
}
