package video

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

type fakeWHEP struct {
	mu          sync.Mutex
	posts       atomic.Uint64
	deletes     atomic.Uint64
	sessions    map[string]*sessionHandle
	generation  atomic.Uint64
	vary        bool
}

type sessionHandle struct {
	pc     *webrtc.PeerConnection
	cancel context.CancelFunc
}

func newFakeWHEP() *fakeWHEP {
	return &fakeWHEP{sessions: make(map[string]*sessionHandle)}
}

func (f *fakeWHEP) handler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/dm/pi01/cam0/whep":
		f.handlePost(w, r)
	case r.Method == http.MethodDelete:
		f.handleDelete(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeWHEP) handlePost(w http.ResponseWriter, r *http.Request) {
	offerSDP, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	pc, track, err := newAnswererPC()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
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
	if err := pc.SetLocalDescription(answer); err != nil {
		_ = pc.Close()
		http.Error(w, err.Error(), 500)
		return
	}
	<-gather
	local := pc.LocalDescription()
	id := fmt.Sprintf("sess-%d", f.posts.Add(1))
	pushCtx, pushCancel := context.WithCancel(context.Background())
	f.mu.Lock()
	f.sessions[id] = &sessionHandle{pc: pc, cancel: pushCancel}
	f.mu.Unlock()

	go f.pushRTP(pushCtx, pc, track)

	w.Header().Set("Location", "/dm/pi01/cam0/whep/"+id)
	w.Header().Set("Content-Type", "application/sdp")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(local.SDP))
}

func (f *fakeWHEP) handleDelete(w http.ResponseWriter, r *http.Request) {
	f.deletes.Add(1)
	id := r.URL.Path[len("/dm/pi01/cam0/whep/"):]
	f.mu.Lock()
	h := f.sessions[id]
	delete(f.sessions, id)
	f.mu.Unlock()
	if h != nil {
		h.cancel()
		_ = h.pc.Close()
	}
	w.WriteHeader(http.StatusOK)
}

func (f *fakeWHEP) pushRTP(ctx context.Context, pc *webrtc.PeerConnection, track *webrtc.TrackLocalStaticRTP) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	gen := f.generation.Add(1)
	var seq uint16 = 1000
	var ts uint32 = 90000
	ssrc := uint32(0xAABBCCDD)
	if f.vary {
		seq = uint16(gen)*20000 + 1000
		ts = 100
		ssrc = 0xA0000000 + uint32(gen)
	}
	for {
		select {
		case <-ctx.Done():
			_ = pc.Close()
			return
		case <-ticker.C:
			pkt := &rtp.Packet{
				Header: rtp.Header{
					Version:        2,
					Marker:         true,
					PayloadType:    102,
					SequenceNumber: seq,
					Timestamp:      ts,
					SSRC:           ssrc,
				},
				Payload: []byte{0x01, 0x02, 0x03, 0x04},
			}
			seq++
			ts += 3000
			if err := track.WriteRTP(pkt); err != nil {
				return
			}
		}
	}
}

func (f *fakeWHEP) killCurrentSessions() {
	f.mu.Lock()
	hs := make([]*sessionHandle, 0, len(f.sessions))
	for id, h := range f.sessions {
		hs = append(hs, h)
		delete(f.sessions, id)
	}
	f.mu.Unlock()
	for _, h := range hs {
		h.cancel()
		_ = h.pc.Close()
	}
}

func newAnswererPC() (*webrtc.PeerConnection, *webrtc.TrackLocalStaticRTP, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, nil, err
	}
	i := &interceptor.Registry{}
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

func TestIntegrationWHEPForwardAndReconnect(t *testing.T) {
	fake := newFakeWHEP()
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer srv.Close()
	defer fake.killCurrentSessions()

	udpLn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpLn.Close()
	outPort := udpLn.LocalAddr().(*net.UDPAddr).Port

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "video.yaml")
	content := fmt.Sprintf(`
video:
  auth:
    mode: none
  whep_base_url: %q
  path: "dm/pi01/cam0"
  output:
    host: "127.0.0.1"
    port: %d
    payload_type: 96
  no_media_timeout: 2s
  status_interval: 1s
  ice_gather_timeout: 5s
`, srv.URL, outPort)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logBuf lockedBuffer
	sup, err := NewSupervisor(cfg, &logBuf)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- sup.Run(ctx) }()

	deadline := time.Now().Add(15 * time.Second)
	var first *rtp.Packet
	buf := make([]byte, 1500)
	_ = udpLn.SetReadDeadline(deadline)
	for time.Now().Before(deadline) {
		n, _, err := udpLn.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("udp read first: %v", err)
		}
		pkt := &rtp.Packet{}
		if err := pkt.Unmarshal(buf[:n]); err != nil {
			continue
		}
		if pkt.PayloadType != 96 {
			t.Fatalf("pt=%d want 96", pkt.PayloadType)
		}
		if pkt.SequenceNumber == 0 && pkt.Timestamp == 0 {
			t.Fatal("empty rtp header")
		}
		first = pkt
		break
	}
	if first == nil {
		t.Fatal("no rtp received")
	}
	if fake.posts.Load() < 1 {
		t.Fatal("expected WHEP POST")
	}

	// Force publisher PC close → client should reconnect with a new POST.
	postsBefore := fake.posts.Load()
	fake.killCurrentSessions()

	reconnected := false
	deadline = time.Now().Add(20 * time.Second)
	_ = udpLn.SetReadDeadline(deadline)
	for time.Now().Before(deadline) {
		if fake.posts.Load() > postsBefore {
			reconnected = true
			n, _, err := udpLn.ReadFromUDP(buf)
			if err != nil {
				continue
			}
			pkt := &rtp.Packet{}
			if err := pkt.Unmarshal(buf[:n]); err != nil {
				continue
			}
			if pkt.PayloadType != 96 {
				t.Fatalf("after reconnect pt=%d", pkt.PayloadType)
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !reconnected {
		t.Fatal("expected reconnect POST after PC close")
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		text := logBuf.String()
		if strings.Contains(text, "nacks_sent=") && strings.Contains(text, "ice_pair=local=") && strings.Contains(text, "dropped_foreign=") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if text := logBuf.String(); !strings.Contains(text, "nacks_sent=") || !strings.Contains(text, "ice_pair=local=") || !strings.Contains(text, "dropped_foreign=") {
		t.Fatalf("status missing nacks, ice pair, or dropped_foreign: %s", text)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("supervisor did not stop")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fake.deletes.Load() > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected DELETE on shutdown, got %d", fake.deletes.Load())
}

func TestIntegrationContinuousAcrossReconnect(t *testing.T) {
	fake := newFakeWHEP()
	fake.vary = true
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer srv.Close()
	defer fake.killCurrentSessions()

	udpLn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpLn.Close()
	cfg := testVideoConfig(t, srv.URL, udpLn.LocalAddr().(*net.UDPAddr).Port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sup, err := NewSupervisor(cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = sup.Run(ctx) }()

	buf := make([]byte, 1500)
	readPkt := func(d time.Duration) *rtp.Packet {
		t.Helper()
		_ = udpLn.SetReadDeadline(time.Now().Add(d))
		n, _, err := udpLn.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("udp read: %v", err)
		}
		pkt := &rtp.Packet{}
		if err := pkt.Unmarshal(buf[:n]); err != nil {
			t.Fatal(err)
		}
		return pkt
	}

	var prev *rtp.Packet
	for i := 0; i < 6; i++ {
		pkt := readPkt(15 * time.Second)
		assertContinuous(t, prev, pkt)
		prev = pkt
	}
	postsBefore := fake.posts.Load()
	fake.killCurrentSessions()
	sawReconnect := false
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pkt := readPkt(time.Until(deadline))
		assertContinuous(t, prev, pkt)
		prev = pkt
		if fake.posts.Load() > postsBefore {
			sawReconnect = true
			for i := 0; i < 4; i++ {
				pkt = readPkt(15 * time.Second)
				assertContinuous(t, prev, pkt)
				prev = pkt
			}
			break
		}
	}
	if !sawReconnect {
		t.Fatal("expected reconnect")
	}
	cancel()
}

func assertContinuous(t *testing.T, prev, pkt *rtp.Packet) {
	t.Helper()
	if pkt.PayloadType != 96 || !bytes.Equal(pkt.Payload, []byte{0x01, 0x02, 0x03, 0x04}) {
		t.Fatalf("unexpected packet pt=%d payload=%x", pkt.PayloadType, pkt.Payload)
	}
	if pkt.SSRC == 0 || pkt.SSRC == 0xA0000001 || pkt.SSRC == 0xA0000002 {
		t.Fatalf("output ssrc leaked input identity %x", pkt.SSRC)
	}
	if prev == nil {
		return
	}
	if pkt.SSRC != prev.SSRC {
		t.Fatalf("ssrc %x -> %x", prev.SSRC, pkt.SSRC)
	}
	delta := uint16(pkt.SequenceNumber - prev.SequenceNumber)
	if delta == 0 || delta > 30 {
		t.Fatalf("seq jump %d -> %d", prev.SequenceNumber, pkt.SequenceNumber)
	}
	if int32(pkt.Timestamp-prev.Timestamp) <= 0 {
		t.Fatalf("ts backwards %d -> %d", prev.Timestamp, pkt.Timestamp)
	}
}

func testVideoConfig(t *testing.T, base string, port int) *File {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "video.yaml")
	content := fmt.Sprintf(`
video:
  auth:
    mode: none
  whep_base_url: %q
  path: "dm/pi01/cam0"
  output:
    host: "127.0.0.1"
    port: %d
    payload_type: 96
  no_media_timeout: 2s
  status_interval: 1s
  ice_gather_timeout: 5s
`, base, port)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
