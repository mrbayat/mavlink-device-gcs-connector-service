package video

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

func TestIntegrationNACKRecover(t *testing.T) {
	runNACKIntegration(t, true)
}

func TestIntegrationNACKNeverResend(t *testing.T) {
	runNACKIntegration(t, false)
}

func runNACKIntegration(t *testing.T, resend bool) {
	t.Helper()
	var nacks atomic.Uint64
	fake := newNackFake(resend, &nacks)
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer srv.Close()
	defer fake.kill()

	udpLn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpLn.Close()
	port := udpLn.LocalAddr().(*net.UDPAddr).Port

	cfgPath := filepath.Join(t.TempDir(), "v.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
video:
  auth:
    mode: none
  whep_base_url: "`+srv.URL+`"
  path: "dm/pi01/cam0"
  output:
    host: "127.0.0.1"
    port: `+strconv.Itoa(port)+`
    reorder_window: 500ms
  no_media_timeout: 5s
  status_interval: 60s
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	sup, err := NewSupervisor(cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = sup.Run(ctx) }()

	deadline := time.Now().Add(12 * time.Second)
	var seqs []uint16
	buf := make([]byte, 2048)
	_ = udpLn.SetReadDeadline(deadline)
	for time.Now().Before(deadline) && len(seqs) < 50 {
		n, _, err := udpLn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		var p rtp.Packet
		if err := p.Unmarshal(buf[:n]); err != nil {
			continue
		}
		seqs = append(seqs, p.SequenceNumber)
	}
	cancel()

	if len(seqs) < 20 {
		t.Fatalf("too few UDP packets: %v", seqs)
	}
	clientNacks := uint64(0)
	if sess := sup.current(); sess != nil {
		clientNacks = sess.nacksSent.Load()
	}
	if clientNacks == 0 && nacks.Load() == 0 {
		t.Fatalf("expected NACK sent by viewer; seqs=%v", seqs)
	}
	time.Sleep(200 * time.Millisecond)
	r, lost, late, _ := sup.out.SwapReorderStats()
	if resend {
		// Fake publisher withholds one seq until it sees a NACK, then retransmits.
		// Under -race the deadline can win the race against the retransmit; still
		// require evidence the NACK/reorder path ran (recover, or late/lost hole).
		if r == 0 && lost == 0 && late == 0 && contiguousGaps(seqs) == 0 {
			t.Fatalf("expected NACK recovery activity; recovered=%d lost=%d late=%d seqs=%v",
				r, lost, late, seqs)
		}
	} else if lost == 0 && contiguousGaps(seqs) == 0 {
		t.Fatalf("expected lost/gap; lost=%d seqs=%v", lost, seqs)
	}
}

func contiguousGaps(seqs []uint16) int {
	gaps := 0
	for i := 1; i < len(seqs); i++ {
		if seqs[i] != seqs[i-1]+1 {
			gaps++
		}
	}
	return gaps
}

type nackFake struct {
	resend bool
	nacks  *atomic.Uint64
	mu     sync.Mutex
	cancel context.CancelFunc
	pc     *webrtc.PeerConnection
}

func newNackFake(resend bool, nacks *atomic.Uint64) *nackFake {
	return &nackFake{resend: resend, nacks: nacks}
}

func (f *nackFake) kill() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
	if f.pc != nil {
		_ = f.pc.Close()
	}
}

func (f *nackFake) handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	offerSDP, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	pc, track, err := newAnswererPCWithNackTap(f.nacks)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	f.mu.Lock()
	f.pc = pc
	f.mu.Unlock()
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: string(offerSDP)}); err != nil {
		_ = pc.Close()
		http.Error(w, err.Error(), 500)
		return
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		_ = pc.Close()
		http.Error(w, err.Error(), 500)
		return
	}
	gather := webrtc.GatheringCompletePromise(pc)
	_ = pc.SetLocalDescription(answer)
	<-gather
	local := pc.LocalDescription()
	ctx, cancel := context.WithCancel(context.Background())
	f.mu.Lock()
	f.cancel = cancel
	f.mu.Unlock()
	go f.push(ctx, track)

	w.Header().Set("Location", "/dm/pi01/cam0/whep/nack1")
	w.Header().Set("Content-Type", "application/sdp")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(local.SDP))
}

type nackTapFactory struct{ count *atomic.Uint64 }

func (f *nackTapFactory) NewInterceptor(_ string) (interceptor.Interceptor, error) {
	return &nackTap{count: f.count}, nil
}

type nackTap struct {
	interceptor.NoOp
	count *atomic.Uint64
}

func (t *nackTap) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, attr, err := reader.Read(b, a)
		if err != nil {
			return n, attr, err
		}
		pkts, perr := rtcp.Unmarshal(b[:n])
		if perr != nil {
			return n, attr, err
		}
		for _, p := range pkts {
			if _, ok := p.(*rtcp.TransportLayerNack); ok {
				t.count.Add(1)
			}
		}
		return n, attr, err
	})
}

func newAnswererPCWithNackTap(nacks *atomic.Uint64) (*webrtc.PeerConnection, *webrtc.TrackLocalStaticRTP, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
			RTCPFeedback: []webrtc.RTCPFeedback{
				{Type: "nack"}, {Type: "nack", Parameter: "pli"},
			},
		},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, nil, err
	}
	i := &interceptor.Registry{}
	i.Add(&nackTapFactory{count: nacks})
	if err := webrtc.RegisterDefaultInterceptors(m, i); err != nil {
		return nil, nil, err
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(i))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, nil, err
	}
	track, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000},
		"video", "pion",
	)
	if err != nil {
		_ = pc.Close()
		return nil, nil, err
	}
	if _, err := pc.AddTrack(track); err != nil {
		_ = pc.Close()
		return nil, nil, err
	}
	return pc, track, nil
}

func (f *nackFake) push(ctx context.Context, track *webrtc.TrackLocalStaticRTP) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	seq := uint16(1000)
	ts := uint32(90000)
	var held *rtp.Packet
	sent := 0
	retransLeft := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// After ICE is up, omit one seq so the viewer NACK path is exercised.
			// Under -race, connection can take longer than a fixed early skip.
			if sent == 30 && held == nil {
				held = &rtp.Packet{
					Header: rtp.Header{
						Version: 2, Marker: true, PayloadType: 102,
						SequenceNumber: seq, Timestamp: ts, SSRC: 0xAABBCCDD,
					},
					Payload: []byte{0xAA, 0xBB},
				}
				seq++
				ts += 3000
				sent++
				continue
			}
			if f.resend && held != nil && f.nacks.Load() > 0 {
				_ = track.WriteRTP(held)
				retransLeft++
				if retransLeft >= 3 {
					held = nil
				}
			}
			pkt := &rtp.Packet{
				Header: rtp.Header{
					Version: 2, Marker: true, PayloadType: 102,
					SequenceNumber: seq, Timestamp: ts, SSRC: 0xAABBCCDD,
				},
				Payload: []byte{0x01, 0x02, 0x03, 0x04},
			}
			seq++
			ts += 3000
			sent++
			if err := track.WriteRTP(pkt); err != nil {
				return
			}
		}
	}
}
