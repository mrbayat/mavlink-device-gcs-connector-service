package video

import "github.com/pion/rtp"

// RewritePayloadType sets only the RTP payload type; all other header fields and
// the payload are unchanged (ARCHITECTURE §7).
func RewritePayloadType(pkt *rtp.Packet, pt uint8) {
	if pkt == nil {
		return
	}
	pkt.PayloadType = pt
}

// MarshalWithPT returns the wire bytes after rewriting PT.
func MarshalWithPT(pkt *rtp.Packet, pt uint8) ([]byte, error) {
	RewritePayloadType(pkt, pt)
	return pkt.Marshal()
}
