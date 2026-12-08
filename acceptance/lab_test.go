package acceptance

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mavlink-device-agent-service/agent"
	"mavlink-device-gcs-connector-service/internal/connector"
	"mavlink-device-router-service/devcert"
	"mavlink-device-router-service/mtls"
	"mavlink-device-router-service/router"
)

const (
	serverDNS      = "router.local"
	heartbeatV1Hex = "fe09000101000000000002038104030525"
	heartbeatV2Hex = "fd0900000001010000000000000002038104039fe6"
)

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type env struct {
	ca     *devcert.CA
	pool   *x509.CertPool
	cert   tls.Certificate
	dir    string
	caFile string
	crt    string
	key    string
	fps    map[string]string
	certs  map[string]tls.Certificate
	roles  map[string]string
}

func setupEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	ca, err := devcert.InitCA(filepath.Join(dir, "ca"))
	if err != nil {
		t.Fatal(err)
	}
	srv := filepath.Join(dir, "server")
	if err := ca.IssueServer(srv, serverDNS, devcert.LeafValidity()); err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(srv, "server.pem"), filepath.Join(srv, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(filepath.Join(dir, "ca", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("ca")
	}
	e := &env{
		ca: ca, pool: pool, cert: cert, dir: dir,
		caFile: filepath.Join(dir, "ca", "ca.pem"),
		crt:    filepath.Join(srv, "server.pem"),
		key:    filepath.Join(srv, "server.key"),
		fps:    map[string]string{},
		certs:  map[string]tls.Certificate{},
		roles:  map[string]string{},
	}
	for _, rec := range []struct{ id, role string }{{"device-a", mtls.RoleDMLink}, {"gcs-a", mtls.RoleGCS}} {
		out := filepath.Join(dir, rec.id)
		fp, err := ca.IssueClient(out, rec.id, rec.role, devcert.LeafValidity())
		if err != nil {
			t.Fatal(err)
		}
		c, err := tls.LoadX509KeyPair(filepath.Join(out, "client.pem"), filepath.Join(out, "client.key"))
		if err != nil {
			t.Fatal(err)
		}
		e.fps[rec.id] = fp
		e.certs[rec.id] = c
		e.roles[rec.id] = rec.role
	}
	return e
}

func (e *env) startRouter(t *testing.T, logs io.Writer) *router.Router {
	t.Helper()
	r := router.New(e.cert, e.pool, router.WithLog(logs))
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	r.Apply(e.routerFile(t))
	return r
}

func (e *env) routerFile(t *testing.T) *router.File {
	t.Helper()
	dir := t.TempDir()
	var idents strings.Builder
	idents.WriteString("identities:\n")
	for id, fp := range e.fps {
		fmt.Fprintf(&idents, "  - id: %s\n    role: %s\n    fingerprint: %s\n", id, e.roles[id], fp)
	}
	identPath := filepath.Join(dir, "identities.yaml")
	grantPath := filepath.Join(dir, "grants.yaml")
	if err := os.WriteFile(identPath, []byte(idents.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	grants := "grants:\n  - dm_link: device-a\n    gcs: gcs-a\n    mode: full-duplex\n"
	if err := os.WriteFile(grantPath, []byte(grants), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := router.LoadFiles(identPath, grantPath)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (e *env) clientFiles(id string) (cert, key string) {
	return filepath.Join(e.dir, id, "client.pem"), filepath.Join(e.dir, id, "client.key")
}

func (e *env) deviceTLS() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{e.certs["device-a"]},
		RootCAs:      e.pool,
		ServerName:   serverDNS,
	}
}

func (e *env) gcsTLS() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{e.certs["gcs-a"]},
		RootCAs:      e.pool,
		ServerName:   serverDNS,
	}
}

type pipeLink struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (p *pipeLink) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeLink) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeLink) Close() error {
	_ = p.r.Close()
	return p.w.Close()
}

func newPipes() (link *pipeLink, toAgent *io.PipeWriter, fromAgent *io.PipeReader) {
	fcR, fcW := io.Pipe()
	agR, agW := io.Pipe()
	return &pipeLink{r: fcR, w: agW}, fcW, agR
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeAll(t *testing.T, w io.Writer, p []byte) {
	t.Helper()
	if _, err := w.Write(p); err != nil {
		t.Fatal(err)
	}
}

func readExact(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	buf := make([]byte, n)
	if c, ok := r.(net.Conn); ok {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		defer func() { _ = c.SetReadDeadline(time.Time{}) }()
		if _, err := io.ReadFull(r, buf); err != nil {
			t.Fatal(err)
		}
		return buf
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(r, buf)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		return buf
	case <-time.After(2 * time.Second):
		t.Fatal("read timeout")
		return nil
	}
}

func waitUntil(timeout time.Duration, ok func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

func waitRouter(t *testing.T, r *router.Router, id string) {
	t.Helper()
	if !waitUntil(2*time.Second, func() bool { return r.Connected(id) }) {
		t.Fatalf("%s not connected", id)
	}
}

func waitDisconnected(t *testing.T, r *router.Router, id string) {
	t.Helper()
	if !waitUntil(2*time.Second, func() bool { return !r.Connected(id) }) {
		t.Fatalf("%s still connected", id)
	}
}

func waitSessions(t *testing.T, c *connector.Connector, n uint64) {
	t.Helper()
	if !waitUntil(2*time.Second, func() bool { return c.Stats().Sessions >= n }) {
		t.Fatalf("sessions = %d want >= %d", c.Stats().Sessions, n)
	}
}

type backoffHold struct {
	started chan struct{}
	release chan struct{}
}

func newBackoffHold(t *testing.T) *backoffHold {
	t.Helper()
	h := &backoffHold{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	t.Cleanup(h.allow)
	return h
}

func (h *backoffHold) Sleep(time.Duration) {
	select {
	case h.started <- struct{}{}:
	default:
	}
	<-h.release
}

func (h *backoffHold) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-h.started:
	case <-time.After(2 * time.Second):
		t.Fatal("backoff sleeper not entered")
	}
}

func (h *backoffHold) allow() {
	select {
	case <-h.release:
	default:
		close(h.release)
	}
}

type cutProxy struct {
	ln   net.Listener
	dest string
	mu   sync.Mutex
	cur  []net.Conn
}

func startProxy(t *testing.T, dest string) *cutProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cutProxy{ln: ln, dest: dest}
	go p.serve()
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func (p *cutProxy) Addr() string { return p.ln.Addr().String() }

func (p *cutProxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		d, err := net.Dial("tcp", p.dest)
		if err != nil {
			_ = c.Close()
			continue
		}
		p.mu.Lock()
		p.cur = append(p.cur, c, d)
		p.mu.Unlock()
		go func() { _, _ = io.Copy(d, c); _ = d.Close(); _ = c.Close() }()
		go func() { _, _ = io.Copy(c, d); _ = c.Close(); _ = d.Close() }()
	}
}

func (p *cutProxy) cut() {
	p.mu.Lock()
	conns := p.cur
	p.cur = nil
	p.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *cutProxy) Close() error {
	p.cut()
	return p.ln.Close()
}

func TestLabRoundTripAndReconnectDrop(t *testing.T) {
	e := setupEnv(t)
	logs := &logBuf{}
	r := e.startRouter(t, logs)
	proxy := startProxy(t, r.Addr().String())

	link, toAgent, fromAgent := newPipes()
	devCert, devKey := e.clientFiles("device-a")
	a := agent.New(agent.File{
		Router:     r.Addr().String(),
		ServerName: serverDNS,
		CAFile:     e.caFile,
		CertFile:   devCert,
		KeyFile:    devKey,
		ID:         "device-a",
		Link:       agent.LinkConfig{Mode: "udp", UDPMode: "client", Address: "127.0.0.1:14550"},
	}, e.deviceTLS(), agent.WithLink(link), agent.WithLog(logs))
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })

	hold := newBackoffHold(t)
	var armed sync.Mutex
	ready := false
	sleep := func(d time.Duration) {
		armed.Lock()
		on := ready
		armed.Unlock()
		if !on {
			return
		}
		hold.Sleep(d)
	}
	gcsCert, gcsKey := e.clientFiles("gcs-a")
	c := connector.New(connector.File{
		Router:     proxy.Addr(),
		ServerName: serverDNS,
		CAFile:     e.caFile,
		CertFile:   gcsCert,
		KeyFile:    gcsKey,
		ID:         "gcs-a",
		Device:     "device-a",
		Listen:     "127.0.0.1:0",
	}, e.gcsTLS(), connector.WithSleeper(sleep), connector.WithLog(logs))
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	waitRouter(t, r, "device-a")
	waitRouter(t, r, "gcs-a")
	waitSessions(t, c, 1)

	local, err := net.Dial("tcp", c.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })

	if !waitUntil(2*time.Second, func() bool {
		st := r.Stats()
		return st.DMLinks == 1 && st.GCS == 1 && st.Sessions == 1
	}) {
		t.Fatalf("router stats = %+v", r.Stats())
	}

	down := mustHex(t, heartbeatV1Hex)
	writeAll(t, toAgent, down)
	if got := readExact(t, local, len(down)); !bytes.Equal(got, down) {
		t.Fatalf("down = %x", got)
	}

	up := mustHex(t, heartbeatV2Hex)
	writeAll(t, local, up)
	if got := readExact(t, fromAgent, len(up)); !bytes.Equal(got, up) {
		t.Fatalf("up = %x", got)
	}

	text := logs.String()
	if !strings.Contains(text, "event=session_ok") {
		t.Fatalf("missing session_ok: %s", text)
	}
	if strings.Contains(text, heartbeatV1Hex) || strings.Contains(text, heartbeatV2Hex) {
		t.Fatal("frame hex in log")
	}
	if strings.Contains(text, string(down)) || strings.Contains(text, string(up)) {
		t.Fatal("frame bytes in log")
	}

	droppedBefore := c.Stats().Dropped
	armed.Lock()
	ready = true
	armed.Unlock()
	proxy.cut()
	hold.waitStarted(t)
	waitDisconnected(t, r, "gcs-a")

	writeAll(t, local, down)
	_ = waitUntil(400*time.Millisecond, func() bool { return c.Stats().Dropped >= droppedBefore+1 })
	if c.Stats().Dropped != droppedBefore+1 {
		t.Fatalf("dropped = %d want %d", c.Stats().Dropped, droppedBefore+1)
	}

	hold.allow()
	waitRouter(t, r, "gcs-a")
	waitSessions(t, c, 2)

	writeAll(t, local, up)
	if got := readExact(t, fromAgent, len(up)); !bytes.Equal(got, up) {
		t.Fatalf("after reconnect = %x", got)
	}
}
