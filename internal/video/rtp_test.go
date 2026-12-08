package video

import (
	"bytes"
	"testing"

	"github.com/pion/rtp"
)

func TestRewritePayloadTypePreservesHeader(t *testing.T) {
	orig := &rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			Marker:         true,
			PayloadType:    102,
			SequenceNumber: 0xABCD,
			Timestamp:      0x11223344,
			SSRC:           0x55667788,
		},
		Payload: []byte{0x00, 0x01, 0x02, 0x03},
	}
	before, err := orig.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	pkt := &rtp.Packet{}
	if err := pkt.Unmarshal(before); err != nil {
		t.Fatal(err)
	}
	RewritePayloadType(pkt, 96)
	after, err := pkt.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if pkt.PayloadType != 96 || pkt.SequenceNumber != 0xABCD || pkt.Timestamp != 0x11223344 || pkt.SSRC != 0x55667788 || !pkt.Marker {
		t.Fatalf("%+v", pkt.Header)
	}
	if !bytes.Equal(pkt.Payload, orig.Payload) {
		t.Fatal("payload changed")
	}
	// Only the PT nibble in byte 1 should differ from the original wire form.
	if before[0] != after[0] {
		t.Fatal("version/padding/ext/cc changed")
	}
	if before[1]&0x80 != after[1]&0x80 {
		t.Fatal("marker changed")
	}
	if after[1]&0x7f != 96 {
		t.Fatalf("pt=%d", after[1]&0x7f)
	}
	if !bytes.Equal(before[2:], after[2:]) {
		t.Fatal("bytes after PT changed")
	}
}
