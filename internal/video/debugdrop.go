package video

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

const debugDropEnv = "MAVLINK_VIDEO_DEBUG_DROP_PERCENT"

type debugDropFactory struct {
	percent int
	warn    sync.Once
}

func newDebugDropFactory() *debugDropFactory {
	raw := strings.TrimSpace(os.Getenv(debugDropEnv))
	if raw == "" {
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return nil
	}
	if n > 50 {
		n = 50
	}
	return &debugDropFactory{percent: n}
}

// disableSRTPReplayForDebugDrop turns off SRTP replay protection only when the
// debug-drop interceptor is active. Production (env unset) keeps replay on.
func disableSRTPReplayForDebugDrop(se *webrtc.SettingEngine, drop *debugDropFactory) {
	if drop == nil || se == nil {
		return
	}
	se.DisableSRTPReplayProtection(true)
}

func (f *debugDropFactory) NewInterceptor(_ string) (interceptor.Interceptor, error) {
	return &debugDrop{
		percent: f.percent,
		warn:    &f.warn,
		seen:    make(map[uint16]struct{}),
	}, nil
}

type debugDrop struct {
	interceptor.NoOp
	percent int
	warn    *sync.Once
	mu      sync.Mutex
	// seqs already dropped once — never drop a retransmission of the same seq
	// (otherwise ~p of recoveries are killed and loopback recovery cannot approach 1-p).
	seen map[uint16]struct{}
}

func (d *debugDrop) BindRemoteStream(_ *interceptor.StreamInfo, reader interceptor.RTPReader) interceptor.RTPReader {
	d.warn.Do(func() {
		fmt.Fprintf(os.Stderr, "WARNING: %s=%d is active — randomly dropping inbound RTP (DEV diagnostic only); each seq dropped at most once; SRTP replay protection disabled — DEBUG ONLY\n",
			debugDropEnv, d.percent)
	})
	return interceptor.RTPReaderFunc(func(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
		for {
			n, attr, err := reader.Read(b, a)
			if err != nil {
				return n, attr, err
			}
			if n == 0 {
				return n, attr, err
			}
			var pkt rtp.Packet
			if err := pkt.Unmarshal(b[:n]); err != nil {
				return n, attr, err
			}
			seq := pkt.SequenceNumber
			d.mu.Lock()
			_, already := d.seen[seq]
			if already || rand.Intn(100) >= d.percent {
				d.mu.Unlock()
				return n, attr, err
			}
			d.seen[seq] = struct{}{}
			if len(d.seen) > 4096 {
				d.seen = map[uint16]struct{}{seq: {}}
			}
			d.mu.Unlock()
			continue
		}
	})
}
