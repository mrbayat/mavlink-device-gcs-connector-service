package connector

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mavlink-device-agent-service/agent"
	"mavlink-device-router-service/devcert"
	"mavlink-device-router-service/mtls"
	"mavlink-device-router-service/router"
	"mavlink-device-router-service/tunnel"
)

const (
	serverDNS      = "router.local"
	heartbeatV1Hex = "fe09000101000000000002038104030525"
	heartbeatV2Hex = "fd0900000001010000000000000002038104039fe6"
)

type idRec struct{ id, role string }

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

func setupEnv(t *testing.T, ids ...idRec) *env {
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
	for _, rec := range ids {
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

func (e *env) startRouter(t *testing.T, grants [][2]string) *router.Router {
	t.Helper()
	r := router.New(e.cert, e.pool)
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	r.Apply(e.routerFile(t, grants))
	return r
}

func (e *env) routerFile(t *testing.T, grants [][2]string) *router.File {
	t.Helper()
	dir := t.TempDir()
	var idents string
	idents += "identities:\n"
	for id, fp := range e.fps {
		idents += fmt.Sprintf("  - id: %s\n    role: %s\n    fingerprint: %s\n", id, e.roles[id], fp)
	}
	var gbody string
	gbody += "grants:\n"
	if len(grants) == 0 {
		gbody += "  []\n"
	}
	for _, g := range grants {
		gbody += fmt.Sprintf("  - dm_link: %s\n    gcs: %s\n    mode: full-duplex\n", g[0], g[1])
	}
	identPath := filepath.Join(dir, "identities.yaml")
	grantPath := filepath.Join(dir, "grants.yaml")
	if err := os.WriteFile(identPath, []byte(idents), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(grantPath, []byte(gbody), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := router.LoadFiles(identPath, grantPath)
	if err != nil {
		t.Fatal(err)
	}
	return f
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

func (e *env) agentFile(routerAddr string) agent.File {
	return agent.File{
		Router:     routerAddr,
		ServerName: serverDNS,
		CAFile:     e.caFile,
		CertFile:   filepath.Join(e.dir, "device-a", "client.pem"),
		KeyFile:    filepath.Join(e.dir, "device-a", "client.key"),
		ID:         "device-a",
		Link:       agent.LinkConfig{Mode: "udp", UDPMode: "client", Address: "127.0.0.1:14550"},
	}
}

func (e *env) connectorFile(routerAddr string) File {
	return File{
		Router:     routerAddr,
		ServerName: serverDNS,
		CAFile:     e.caFile,
		CertFile:   filepath.Join(e.dir, "gcs-a", "client.pem"),
		KeyFile:    filepath.Join(e.dir, "gcs-a", "client.key"),
		ID:         "gcs-a",
		Device:     "device-a",
		Listen:     "127.0.0.1:0",
	}
}

func startAgent(t *testing.T, cfg agent.File, tlsCfg *tls.Config, opts ...agent.Option) *agent.Agent {
	t.Helper()
	a := agent.New(cfg, tlsCfg, opts...)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func startConnector(t *testing.T, cfg File, tlsCfg *tls.Config, opts ...Option) *Connector {
	t.Helper()
	c := New(cfg, tlsCfg, opts...)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func waitRouter(t *testing.T, r *router.Router, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if r.Connected(id) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s not connected", id)
}

func waitDisconnected(t *testing.T, r *router.Router, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !r.Connected(id) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s still connected", id)
}

func heartbeat(t *testing.T) []byte {
	t.Helper()
	return mustHex(t, heartbeatV1Hex)
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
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

func waitOpenSession(t *testing.T, c *Connector) uint32 {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sess := c.currentSession(); sess != nil {
			if id := sess.currentID(); id != 0 {
				return id
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no SESSION_OK")
	return 0
}

func waitNewLocal(t *testing.T, c *Connector, prev net.Conn) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		cur := c.local
		c.mu.Unlock()
		if cur != nil && cur != prev {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("local client not replaced")
}

func dialLocal(t *testing.T, c *Connector) net.Conn {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if c.Addr() == nil {
			time.Sleep(time.Millisecond)
			continue
		}
		conn, err := net.Dial("tcp", c.Addr().String())
		if err == nil {
			t.Cleanup(func() { _ = conn.Close() })
			return conn
		}
		last = err
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("dial local: %v", last)
	return nil
}

func writeAll(t *testing.T, w io.Writer, p []byte) {
	t.Helper()
	if _, err := w.Write(p); err != nil {
		t.Fatal(err)
	}
}

func readExact(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	if c, ok := r.(net.Conn); ok {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		defer func() { _ = c.SetReadDeadline(time.Time{}) }()
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			t.Fatal(err)
		}
		return buf
	}
	buf := make([]byte, n)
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

type holdProxy struct {
	ln      net.Listener
	dest    string
	release chan struct{}
	done    chan struct{}
}

func startHoldProxy(t *testing.T, dest string) *holdProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &holdProxy{ln: ln, dest: dest, release: make(chan struct{}), done: make(chan struct{})}
	go p.serve()
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func (p *holdProxy) Addr() string { return p.ln.Addr().String() }

func (p *holdProxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		go p.handle(c)
	}
}

func (p *holdProxy) handle(c net.Conn) {
	select {
	case <-p.release:
	case <-p.done:
		_ = c.Close()
		return
	}
	d, err := net.Dial("tcp", p.dest)
	if err != nil {
		_ = c.Close()
		return
	}
	go func() { _, _ = io.Copy(d, c); _ = d.Close(); _ = c.Close() }()
	go func() { _, _ = io.Copy(c, d); _ = c.Close(); _ = d.Close() }()
}

func (p *holdProxy) allow() {
	select {
	case <-p.release:
	default:
		close(p.release)
	}
}

func (p *holdProxy) Close() error {
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	p.allow()
	return p.ln.Close()
}

type dataSpy struct {
	net.Conn
	mu       sync.Mutex
	wbuf     []byte
	rbuf     []byte
	dataSids []uint32
	okSid    uint32
}

func (s *dataSpy) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.wbuf = append(s.wbuf, p...)
	s.consume(&s.wbuf, true)
	s.mu.Unlock()
	return s.Conn.Write(p)
}

func (s *dataSpy) Read(p []byte) (int, error) {
	n, err := s.Conn.Read(p)
	if n > 0 {
		s.mu.Lock()
		s.rbuf = append(s.rbuf, p[:n]...)
		s.consume(&s.rbuf, false)
		s.mu.Unlock()
	}
	return n, err
}

func (s *dataSpy) consume(buf *[]byte, outbound bool) {
	for {
		b := *buf
		if len(b) < 11 {
			return
		}
		if b[0] != 0xA1 {
			*buf = b[1:]
			continue
		}
		plen := int(binary.BigEndian.Uint32(b[7:11]))
		need := 11 + plen
		if plen < 0 || len(b) < need {
			return
		}
		typ := b[2]
		sid := binary.BigEndian.Uint32(b[3:7])
		if outbound && typ == byte(tunnel.TypeData) {
			s.dataSids = append(s.dataSids, sid)
		}
		if !outbound && typ == byte(tunnel.TypeSessionOK) && sid != 0 {
			s.okSid = sid
		}
		*buf = b[need:]
	}
}

func (s *dataSpy) lastData() (uint32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.dataSids) == 0 {
		return 0, false
	}
	return s.dataSids[len(s.dataSids)-1], true
}

func (s *dataSpy) sessionOK() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.okSid
}

func waitSessionOK(t *testing.T, spy *dataSpy) uint32 {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sid := spy.sessionOK(); sid != 0 {
			return sid
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no SESSION_OK")
	return 0
}

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []*fakeWaiter
}

type fakeWaiter struct {
	deadline time.Time
	ch       chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1_700_000_000, 0)}
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	deadline := c.now.Add(d)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, &fakeWaiter{deadline: deadline, ch: ch})
	return ch
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	for {
		idx := -1
		for i, w := range c.waiters {
			if !w.deadline.After(c.now) {
				if idx < 0 || w.deadline.Before(c.waiters[idx].deadline) {
					idx = i
				}
			}
		}
		if idx < 0 {
			c.mu.Unlock()
			return
		}
		w := c.waiters[idx]
		c.waiters = append(c.waiters[:idx], c.waiters[idx+1:]...)
		now := c.now
		c.mu.Unlock()
		select {
		case w.ch <- now:
		default:
		}
		c.mu.Lock()
	}
}

func TestLocalFrameRoundTrip(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})

	link, toAgent, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))

	spyc := make(chan *dataSpy, 1)
	conn := startConnector(t, e.connectorFile(r.Addr().String()), e.gcsTLS(), WithSleeper(func(time.Duration) {}), WithDialer(func(addr string, cfg *tls.Config) (net.Conn, error) {
		c, err := tls.Dial("tcp", addr, cfg)
		if err != nil {
			return nil, err
		}
		s := &dataSpy{Conn: c}
		select {
		case spyc <- s:
		default:
		}
		return s, nil
	}))

	waitRouter(t, r, "device-a")
	waitRouter(t, r, "gcs-a")
	var spy *dataSpy
	select {
	case spy = <-spyc:
	case <-time.After(2 * time.Second):
		t.Fatal("no dialer spy")
	}
	sid := waitSessionOK(t, spy)

	local := dialLocal(t, conn)
	down := heartbeat(t)
	writeAll(t, toAgent, down)
	if got := readExact(t, local, len(down)); !bytes.Equal(got, down) {
		t.Fatalf("down = %x", got)
	}

	up := mustHex(t, heartbeatV2Hex)
	writeAll(t, local, up)
	if got := readExact(t, fromAgent, len(up)); !bytes.Equal(got, up) {
		t.Fatalf("up = %x", got)
	}
	dataSid, ok := spy.lastData()
	if !ok || dataSid != sid {
		t.Fatalf("data session %d ok=%v want %d", dataSid, ok, sid)
	}
}

func TestFrameBeforeSessionOKDropped(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})
	link, toAgent, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))
	waitRouter(t, r, "device-a")

	proxy := startHoldProxy(t, r.Addr().String())
	conn := startConnector(t, e.connectorFile(proxy.Addr()), e.gcsTLS())
	local := dialLocal(t, conn)

	dropped := heartbeat(t)
	writeAll(t, local, dropped)
	time.Sleep(20 * time.Millisecond)

	proxy.allow()
	waitRouter(t, r, "gcs-a")

	up := mustHex(t, heartbeatV2Hex)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if r.Connected("gcs-a") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	writeAll(t, local, up)
	if got := readExact(t, fromAgent, len(up)); !bytes.Equal(got, up) {
		t.Fatalf("after session = %x", got)
	}
	_ = toAgent
}

func TestDeviceOfflineThenSession(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})
	hold := newBackoffHold(t)
	conn := startConnector(t, e.connectorFile(r.Addr().String()), e.gcsTLS(), WithSleeper(hold.Sleep))
	local := dialLocal(t, conn)
	waitRouter(t, r, "gcs-a")
	hold.waitStarted(t)

	dropped := heartbeat(t)
	writeAll(t, local, dropped)

	link, _, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))
	waitRouter(t, r, "device-a")
	hold.allow()
	waitRouter(t, r, "gcs-a")
	waitOpenSession(t, conn)

	up := mustHex(t, heartbeatV2Hex)
	writeAll(t, local, up)
	if got := readExact(t, fromAgent, len(up)); !bytes.Equal(got, up) {
		t.Fatalf("after session = %x", got)
	}
}

func TestReconnectDropsOfflineFrames(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})
	proxy := startProxy(t, r.Addr().String())

	link, toAgent, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))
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
	conn := startConnector(t, e.connectorFile(proxy.Addr()), e.gcsTLS(), WithSleeper(sleep))
	local := dialLocal(t, conn)
	waitRouter(t, r, "device-a")
	waitRouter(t, r, "gcs-a")
	waitOpenSession(t, conn)

	first := heartbeat(t)
	writeAll(t, local, first)
	if got := readExact(t, fromAgent, len(first)); !bytes.Equal(got, first) {
		t.Fatalf("first = %x", got)
	}

	armed.Lock()
	ready = true
	armed.Unlock()
	proxy.cut()
	hold.waitStarted(t)
	waitDisconnected(t, r, "gcs-a")

	dropped := mustHex(t, heartbeatV2Hex)
	writeAll(t, local, dropped)

	hold.allow()
	waitRouter(t, r, "gcs-a")
	waitOpenSession(t, conn)

	writeAll(t, local, first)
	if got := readExact(t, fromAgent, len(first)); !bytes.Equal(got, first) {
		t.Fatalf("after reconnect = %x", got)
	}
	_ = toAgent
}

func TestForeignCANotRegistered(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})

	other, err := devcert.InitCA(filepath.Join(e.dir, "other-ca"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.IssueClient(filepath.Join(e.dir, "foreign"), "gcs-a", mtls.RoleGCS, devcert.LeafValidity()); err != nil {
		t.Fatal(err)
	}
	foreign, err := tls.LoadX509KeyPair(
		filepath.Join(e.dir, "foreign", "client.pem"),
		filepath.Join(e.dir, "foreign", "client.key"),
	)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{foreign},
		RootCAs:      e.pool,
		ServerName:   serverDNS,
	}
	startConnector(t, e.connectorFile(r.Addr().String()), tlsCfg, WithSleeper(func(time.Duration) {}))

	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if r.Connected("gcs-a") {
			t.Fatal("foreign CA registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBackoffSequenceUsesSleeper(t *testing.T) {
	var mu sync.Mutex
	var got []time.Duration
	sleep := func(d time.Duration) {
		mu.Lock()
		got = append(got, d)
		mu.Unlock()
	}
	units := []float64{0, 0.5, 1, 0.25, 0.75, 0.1, 0.9, 0.4}
	i := 0
	unit := func() float64 {
		u := units[i%len(units)]
		i++
		return u
	}

	cfg := File{
		Router:     "127.0.0.1:1",
		ServerName: serverDNS,
		ID:         "gcs-a",
		Device:     "device-a",
		Listen:     "127.0.0.1:0",
	}
	startConnector(t, cfg, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverDNS},
		WithSleeper(sleep), WithRandUnit(unit))

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 8 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d delays", n)
		}
		time.Sleep(time.Millisecond)
	}

	mu.Lock()
	delays := append([]time.Duration(nil), got[:8]...)
	mu.Unlock()
	for attempt, d := range delays {
		base := backoffBase(attempt)
		if base > backoffMax {
			t.Fatalf("base %v > 30s", base)
		}
		lo := time.Duration(float64(base) * (1 - backoffJitter))
		hi := time.Duration(float64(base) * (1 + backoffJitter))
		if d < lo || d > hi {
			t.Fatalf("attempt %d delay %v not in [%v, %v] (base %v)", attempt, d, lo, hi, base)
		}
		if d > backoffMax+time.Duration(float64(backoffMax)*backoffJitter) {
			t.Fatalf("delay %v exceeds 30s + jitter", d)
		}
	}
	if backoffBase(5) != backoffMax || backoffBase(7) != backoffMax {
		t.Fatalf("cap = %v %v", backoffBase(5), backoffBase(7))
	}
}

func TestSecondLocalClientTakesOver(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})
	link, _, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))
	conn := startConnector(t, e.connectorFile(r.Addr().String()), e.gcsTLS(), WithSleeper(func(time.Duration) {}))
	first := dialLocal(t, conn)
	waitRouter(t, r, "device-a")
	waitRouter(t, r, "gcs-a")
	waitOpenSession(t, conn)

	probe := heartbeat(t)
	writeAll(t, first, probe)
	if got := readExact(t, fromAgent, len(probe)); !bytes.Equal(got, probe) {
		t.Fatalf("first = %x", got)
	}

	conn.mu.Lock()
	prev := conn.local
	conn.mu.Unlock()
	second := dialLocal(t, conn)
	waitNewLocal(t, conn, prev)
	_ = first.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	n, err := first.Read(make([]byte, 1))
	if n > 0 || err == nil {
		t.Fatal("first client still live")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatal("first client still live")
	}

	frame := mustHex(t, heartbeatV2Hex)
	time.Sleep(10 * time.Millisecond)
	writeAll(t, second, frame)
	if got := readExact(t, fromAgent, len(frame)); !bytes.Equal(got, frame) {
		t.Fatalf("second = %x", got)
	}
}

func TestDeadAfterSilenceUsesClock(t *testing.T) {
	e := setupEnv(t, idRec{"gcs-a", mtls.RoleGCS}, idRec{"device-a", mtls.RoleDMLink})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{e.cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    e.pool,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	opened := make(chan struct{}, 1)
	closed := make(chan struct{})
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		rd := tunnel.NewReader(c)
		for {
			msg, err := rd.ReadMessage()
			if err != nil {
				close(closed)
				return
			}
			if _, ok := msg.(tunnel.OpenSession); ok {
				select {
				case opened <- struct{}{}:
				default:
				}
			}
		}
	}()

	clock := newFakeClock()
	startConnector(t, e.connectorFile(ln.Addr().String()), e.gcsTLS(),
		WithClock(clock), WithSleeper(func(time.Duration) {}))

	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("no OPEN_SESSION")
	}
	clock.Advance(7 * time.Second)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("connection still alive after 7s silence")
	}
}

func TestRevokeGrantDropsLocalAndKeepsAgent(t *testing.T) {
	e := setupEnv(t, idRec{"device-a", mtls.RoleDMLink}, idRec{"gcs-a", mtls.RoleGCS})
	r := e.startRouter(t, [][2]string{{"device-a", "gcs-a"}})
	link, _, fromAgent := newPipes()
	startAgent(t, e.agentFile(r.Addr().String()), e.deviceTLS(), agent.WithLink(link))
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
	conn := startConnector(t, e.connectorFile(r.Addr().String()), e.gcsTLS(), WithSleeper(sleep))
	local := dialLocal(t, conn)
	waitRouter(t, r, "device-a")
	waitRouter(t, r, "gcs-a")
	waitOpenSession(t, conn)

	first := heartbeat(t)
	writeAll(t, local, first)
	if got := readExact(t, fromAgent, len(first)); !bytes.Equal(got, first) {
		t.Fatalf("first = %x", got)
	}

	armed.Lock()
	ready = true
	armed.Unlock()
	r.Apply(e.routerFile(t, nil))
	if !r.Connected("device-a") {
		t.Fatal("agent closed after revoke")
	}
	hold.waitStarted(t)

	leaked := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 64)
		n, err := fromAgent.Read(buf)
		if err == nil && n > 0 {
			leaked <- append([]byte(nil), buf[:n]...)
		}
	}()
	writeAll(t, local, mustHex(t, heartbeatV2Hex))
	select {
	case b := <-leaked:
		t.Fatalf("frame after CLOSE reached device: %x", b)
	case <-time.After(80 * time.Millisecond):
	}
	if !r.Connected("device-a") {
		t.Fatal("agent closed because of connector")
	}
}

func TestListenZeroAllowed(t *testing.T) {
	f, err := parse([]byte(validYAML(t, map[string]string{"listen": "0.0.0.0:5760"})))
	if err != nil {
		t.Fatal(err)
	}
	if f.Listen != "0.0.0.0:5760" {
		t.Fatalf("listen = %s", f.Listen)
	}
}
