package video

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// State of the video viewer loop.
type State string

const (
	StateConnecting State = "connecting"
	StateStreaming  State = "streaming"
	StateBackoff    State = "backoff"
)

var h264FMTPs = []string{
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e028",
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42c028",
}

type sessionStats struct {
	packets atomic.Uint64
	bytes   atomic.Uint64
	sendErr atomic.Uint64
}

// Session is one WHEP watch attempt: PeerConnection + UDP forwarder.
type Session struct {
	cfg   *File
	whep  *WHEPClient
	log   *logger
	udp   *net.UDPConn
	out   *streamOutput
	gaps  SeqGapCounter
	stats sessionStats

	state    atomic.Value // State
	ice      atomic.Value // string
	lastPkt  atomic.Int64
	firstPkt atomic.Int64
	nacksSent atomic.Uint64

	pc        atomic.Pointer[webrtc.PeerConnection]
	location  string
	bearer    string
	mu        sync.Mutex
	forwarded atomic.Bool
}

func newSession(cfg *File, whep *WHEPClient, log *logger, udp *net.UDPConn, out *streamOutput) *Session {
	s := &Session{cfg: cfg, whep: whep, log: log, udp: udp, out: out}
	s.state.Store(StateConnecting)
	s.ice.Store("new")
	return s
}

func (s *Session) State() State {
	v, _ := s.state.Load().(State)
	return v
}

func (s *Session) LastPacketUnixNano() int64 { return s.lastPkt.Load() }

// StableFor reports whether media flowed for at least d before the session ended.
func (s *Session) StableFor(d time.Duration) bool {
	first := s.firstPkt.Load()
	last := s.lastPkt.Load()
	if first == 0 || last == 0 {
		return false
	}
	return time.Duration(last-first) >= d
}

func (s *Session) SwapInterval() (pkts, bytes, gaps, sendErr uint64) {
	return s.stats.packets.Swap(0), s.stats.bytes.Swap(0), s.gaps.SwapGaps(), s.stats.sendErr.Swap(0)
}

func (s *Session) ICEState() string {
	v, _ := s.ice.Load().(string)
	return v
}

// IntervalExtras returns NACKs sent since the previous call and the selected ICE pair.
func (s *Session) IntervalExtras() (nacks uint32, pair string) {
	_, pair = peerMediaStats(s.pc.Load())
	delta := s.nacksSent.Swap(0)
	if delta > uint64(^uint32(0)) {
		return ^uint32(0), pair
	}
	return uint32(delta), pair
}

// IntervalReorder returns reorder-buffer counters for the status line.
func (s *Session) IntervalReorder() (recovered, lost, lateDropped, maxDepth uint64) {
	if s.out == nil {
		return 0, 0, 0, 0
	}
	return s.out.SwapReorderStats()
}

func (s *Session) Location() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.location
}

func (s *Session) setLocation(loc, bearer string) {
	s.mu.Lock()
	s.location = loc
	s.bearer = bearer
	s.mu.Unlock()
}

func (s *Session) bearerToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bearer
}

// Run connects via WHEP and forwards until ctx cancelled or media/PC failure.
func (s *Session) Run(ctx context.Context) error {
	s.out.beginSession()
	s.out.SetEmit(func(wire []byte) { s.writeUDP(wire) })
	pc, err := newRecvPeerConnection(&s.nacksSent)
	if err != nil {
		return err
	}
	s.pc.Store(pc)

	failCh := make(chan error, 1)
	notifyFail := func(err error) {
		select {
		case failCh <- err:
		default:
		}
	}

	var disc iceDisconnectWatch
	pc.OnICEConnectionStateChange(func(st webrtc.ICEConnectionState) {
		s.ice.Store(st.String())
		s.log.event("event", "ice_state", "state", st.String())
		switch st {
		case webrtc.ICEConnectionStateDisconnected:
			disc.arm(iceDisconnectGrace, func() {
				notifyFail(fmt.Errorf("ice disconnected grace exceeded"))
			})
		case webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
			disc.stop()
			notifyFail(fmt.Errorf("ice %s", st.String()))
		default:
			disc.stop()
		}
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		s.log.event("event", "pc_state", "state", st.String())
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			notifyFail(fmt.Errorf("pc %s", st.String()))
		}
	})

	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		_ = pc.Close()
		return err
	}

	pc.OnTrack(func(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		if !strings.EqualFold(track.Codec().MimeType, webrtc.MimeTypeH264) || !s.forwarded.CompareAndSwap(false, true) {
			go discardTrack(track)
			return
		}
		s.state.Store(StateStreaming)
		s.log.event("event", "track", "codec", track.Codec().MimeType, "pt", strconv.Itoa(int(track.PayloadType())),
			"ssrc", strconv.FormatUint(uint64(track.SSRC()), 10))
		go drainRTCP(receiver)
		// PLI on track start is harmless; MediaMTX cannot forward it to an SRT publisher
		// (ARCHITECTURE §7). Picture start relies on GOP ≈ 1 s on the Pi.
		pli := &rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}
		if err := pc.WriteRTCP([]rtcp.Packet{pli}); err != nil {
			s.log.event("event", "pli_error", "err", err.Error())
		} else {
			s.log.event("event", "pli_sent", "note", "does_not_reach_pi")
		}
		go func() {
			s.forwardTrack(ctx, track)
			notifyFail(fmt.Errorf("track ended"))
		}()
	})

	if err := s.negotiateWHEP(ctx, pc); err != nil {
		_ = pc.Close()
		return err
	}

	select {
	case <-ctx.Done():
		s.shutdown()
		return ctx.Err()
	case err := <-failCh:
		s.shutdown()
		return err
	}
}

func (s *Session) negotiateWHEP(ctx context.Context, pc *webrtc.PeerConnection) error {
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	gather := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return err
	}
	select {
	case <-gather:
	case <-time.After(s.cfg.ICEGatherTimeout):
		return fmt.Errorf("ice gather timeout")
	case <-ctx.Done():
		return ctx.Err()
	}
	local := pc.LocalDescription()
	if local == nil {
		return fmt.Errorf("nil local description")
	}

	res, err := s.whep.PostOffer(ctx, s.cfg.WHEPURL(), local.SDP)
	if err != nil {
		return err
	}
	s.setLocation(res.Location, res.Token)
	s.log.event("event", "whep_connected", "location", res.Location)

	return pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  res.AnswerSDP,
	})
}

func newRecvPeerConnection(nackSent *atomic.Uint64) (*webrtc.PeerConnection, error) {
	m := &webrtc.MediaEngine{}
	for _, fmtp := range h264FMTPs {
		if err := m.RegisterCodec(webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{
				MimeType:    webrtc.MimeTypeH264,
				ClockRate:   90000,
				SDPFmtpLine: fmtp,
				RTCPFeedback: []webrtc.RTCPFeedback{
					{Type: "nack"},
					{Type: "nack", Parameter: "pli"},
					{Type: "goog-remb"},
				},
			},
			PayloadType: 96,
		}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	i := &interceptor.Registry{}
	if nackSent == nil {
		nackSent = new(atomic.Uint64)
	}
	drop := newDebugDropFactory()
	if err := registerVideoInterceptors(m, i, nackSent, drop); err != nil {
		return nil, err
	}
	se := webrtc.SettingEngine{}
	disableSRTPReplayForDebugDrop(&se, drop)
	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(m),
		webrtc.WithInterceptorRegistry(i),
		webrtc.WithSettingEngine(se),
	)
	return api.NewPeerConnection(webrtc.Configuration{})
}

func drainRTCP(receiver *webrtc.RTPReceiver) {
	buf := make([]byte, 1500)
	for {
		if _, _, err := receiver.Read(buf); err != nil {
			return
		}
	}
}

func discardTrack(track *webrtc.TrackRemote) {
	for {
		if _, _, err := track.ReadRTP(); err != nil {
			return
		}
	}
}

// iceDisconnectWatch arms a one-shot timer while ICE is disconnected.
type iceDisconnectWatch struct {
	mu    sync.Mutex
	timer *time.Timer
}

func (w *iceDisconnectWatch) arm(d time.Duration, fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer == nil {
		w.timer = time.AfterFunc(d, fn)
	}
}

func (w *iceDisconnectWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}

func (s *Session) forwardTrack(ctx context.Context, track *webrtc.TrackRemote) {
	for {
		pkt, attr, err := track.ReadRTP()
		if err != nil {
			return
		}
		if ctx.Err() != nil {
			return
		}
		s.handleRTP(pkt, attr)
	}
}

func (s *Session) handleRTP(pkt *rtp.Packet, attr interceptor.Attributes) {
	// pushEmit holds emitMu across seq assignment + UDP write so the deadline
	// timer cannot interleave a later out-seq ahead of this batch.
	if s.out.pushEmit(pkt, attr, s.cfg.PayloadType, s.writeUDP) {
		// Input gaps (what the network did), independent of reorder recovery.
		s.gaps.Observe(pkt.SequenceNumber)
	}
}

func (s *Session) writeUDP(wire []byte) {
	now := time.Now().UnixNano()
	s.firstPkt.CompareAndSwap(0, now)
	s.lastPkt.Store(now)
	if _, err := s.udp.Write(wire); err != nil {
		s.stats.sendErr.Add(1)
		return
	}
	s.stats.packets.Add(1)
	s.stats.bytes.Add(uint64(len(wire)))
}

func (s *Session) shutdown() {
	loc := s.Location()
	bearer := s.bearerToken()
	if pc := s.pc.Load(); pc != nil {
		_ = pc.Close()
	}
	if loc != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.whep.DeleteSession(ctx, loc, bearer)
		cancel()
		s.log.event("event", "whep_deleted", "location", loc)
	}
}
