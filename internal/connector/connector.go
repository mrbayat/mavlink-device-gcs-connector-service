package connector

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"mavlink-device-agent-service/mavframe"
	"mavlink-device-router-service/tunnel"
)

const (
	healthInterval = 2 * time.Second
	deadAfter      = 7 * time.Second
)

var errStale = errors.New("connector: router connection stale")

// Connector accepts one local GCS TCP client and opens a device session on the router.
type Connector struct {
	cfg    File
	tlsCfg *tls.Config
	extra  mavframe.CRCExtra

	dialer func(addr string, cfg *tls.Config) (net.Conn, error)
	sleep  func(time.Duration)
	unit   func() float64
	clock  Clock

	log logger

	toDevice   atomic.Uint64
	toLocal    atomic.Uint64
	dropped    atomic.Uint64
	sessions   atomic.Uint64
	reconnects atomic.Uint64

	stop chan struct{}
	once sync.Once

	mu       sync.Mutex
	ln       net.Listener
	local    net.Conn
	localGen uint64
	sess     *session
}

type session struct {
	conn  net.Conn
	wmu   sync.Mutex
	mu    sync.Mutex
	id    uint32
	alive chan struct{}
}

// Option configures a Connector.
type Option func(*Connector)

// WithCRCExtra replaces the default mavframe.Common table.
func WithCRCExtra(extra mavframe.CRCExtra) Option {
	return func(c *Connector) { c.extra = extra }
}

// WithSleeper replaces time.Sleep for reconnect and OPEN_SESSION backoff tests.
func WithSleeper(sleep func(time.Duration)) Option {
	return func(c *Connector) { c.sleep = sleep }
}

// WithRandUnit injects the [0,1] jitter source.
func WithRandUnit(unit func() float64) Option {
	return func(c *Connector) { c.unit = unit }
}

// WithClock replaces the HEALTH and stale-connection timers.
func WithClock(clock Clock) Option {
	return func(c *Connector) { c.clock = clock }
}

// WithDialer replaces tls.Dial for outbound router connections.
func WithDialer(d func(addr string, cfg *tls.Config) (net.Conn, error)) Option {
	return func(c *Connector) { c.dialer = d }
}

// New builds a connector. Start listens locally and begins reconnects.
func New(cfg File, tlsCfg *tls.Config, opts ...Option) *Connector {
	c := &Connector{
		cfg:    cfg,
		tlsCfg: tlsCfg,
		stop:   make(chan struct{}),
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.extra == nil {
		c.extra = mavframe.Common()
	}
	if c.clock == nil {
		c.clock = realClock{}
	}
	if c.unit == nil {
		c.unit = randUnit
	}
	if c.dialer == nil {
		c.dialer = func(addr string, cfg *tls.Config) (net.Conn, error) {
			return tls.Dial("tcp", addr, cfg)
		}
	}
	if c.sleep == nil {
		c.sleep = c.waitOrStop
	}
	return c
}

func (c *Connector) waitOrStop(d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-c.stop:
	}
}

// Start listens on the configured loopback address and begins reconnecting.
func (c *Connector) Start() error {
	ln, err := net.Listen("tcp", c.cfg.Listen)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.ln = ln
	c.mu.Unlock()
	go c.acceptLoop(ln)
	go c.connectLoop()
	return nil
}

// Addr is the bound local listen address.
func (c *Connector) Addr() net.Addr {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ln == nil {
		return nil
	}
	return c.ln.Addr()
}

// Close stops reconnects and closes the local listener, client, and router socket.
func (c *Connector) Close() error {
	c.once.Do(func() { close(c.stop) })
	c.mu.Lock()
	ln := c.ln
	local := c.local
	sess := c.sess
	c.ln = nil
	c.local = nil
	c.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	if local != nil {
		_ = local.Close()
	}
	if sess != nil {
		_ = sess.conn.Close()
	}
	return nil
}

func (c *Connector) stopped() bool {
	select {
	case <-c.stop:
		return true
	default:
		return false
	}
}

func (c *Connector) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if c.stopped() {
			_ = conn.Close()
			return
		}
		c.replaceLocal(conn)
	}
}

func (c *Connector) replaceLocal(conn net.Conn) {
	c.mu.Lock()
	old := c.local
	c.local = conn
	c.localGen++
	gen := c.localGen
	c.mu.Unlock()
	go c.localLoop(conn, gen)
	if old != nil {
		_ = old.Close()
	}
}

func (c *Connector) localLoop(conn net.Conn, gen uint64) {
	defer func() {
		c.mu.Lock()
		if c.localGen == gen && c.local == conn {
			c.local = nil
		}
		c.mu.Unlock()
		_ = conn.Close()
	}()
	rd := mavframe.NewReader(conn, c.extra)
	for {
		frame, err := rd.ReadFrame()
		if err != nil {
			return
		}
		c.sendOrDrop(frame)
	}
}

func (c *Connector) writeLocal(p []byte) {
	c.mu.Lock()
	w := c.local
	c.mu.Unlock()
	if w == nil {
		c.addDrop()
		return
	}
	if _, err := w.Write(p); err != nil {
		c.addDrop()
		return
	}
	c.addToLocal()
}

func (c *Connector) sendOrDrop(frame []byte) {
	sess := c.currentSession()
	if sess == nil {
		c.addDrop()
		return
	}
	id := sess.currentID()
	if id == 0 {
		c.addDrop()
		return
	}
	if err := sess.write(tunnel.Data{Session: id, Payload: frame}); err != nil {
		c.addDrop()
		return
	}
	c.addToDevice()
}

func (c *Connector) currentSession() *session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess
}

func (c *Connector) setSession(s *session) {
	c.mu.Lock()
	c.sess = s
	c.mu.Unlock()
}

func (c *Connector) clearSession(s *session) {
	c.mu.Lock()
	if c.sess == s {
		c.sess = nil
	}
	c.mu.Unlock()
}

func (c *Connector) connectLoop() {
	attempt := 0
	prev := false
	for {
		if c.stopped() {
			return
		}
		if prev {
			c.addReconnect()
		}
		ok := c.runConn(&attempt)
		if c.stopped() {
			return
		}
		prev = ok
		if ok {
			attempt = 0
		}
		c.sleep(backoffDelay(attempt, c.unit()))
		if !ok {
			attempt++
		}
	}
}

func (c *Connector) runConn(attempt *int) bool {
	conn, err := c.dialer(c.cfg.Router, c.tlsCfg)
	if err != nil {
		return false
	}
	defer conn.Close()

	if err := writeMsg(conn, tunnel.Hello{Role: tunnel.RoleGCS, ID: c.cfg.ID}); err != nil {
		return false
	}

	sess := &session{conn: conn, alive: make(chan struct{}, 1)}
	c.setSession(sess)
	defer c.clearSession(sess)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events := make(chan tunnel.Message, 8)
	errc := make(chan error, 3)
	go func() { errc <- c.readRouter(sess, events) }()
	go func() { errc <- c.healthLoop(ctx, sess) }()
	go func() { errc <- c.watchDead(ctx, sess) }()

	hadSession := false
	for {
		if err := sess.write(tunnel.OpenSession{DeviceID: c.cfg.Device}); err != nil {
			return hadSession
		}
		select {
		case msg := <-events:
			switch m := msg.(type) {
			case tunnel.SessionOK:
				if m.Session != 0 {
					sess.setID(m.Session)
					hadSession = true
					*attempt = 0
					c.addSessionOK()
					c.log.event("event", "session_ok", "id", c.cfg.ID, "device", c.cfg.Device, "session", formatUint(m.Session))
					ended := c.waitSessionEnd(sess, events, errc)
					c.log.event("event", "session_end", "id", c.cfg.ID, "device", c.cfg.Device)
					if !ended {
						return hadSession
					}
					*attempt = 0
				}
			case tunnel.SessionDeny:
				sess.setID(0)
			case tunnel.Close:
				sess.setID(0)
				if hadSession {
					*attempt = 0
				}
			}
		case <-errc:
			return hadSession
		case <-c.stop:
			return hadSession
		}
		c.sleep(backoffDelay(*attempt, c.unit()))
		if c.stopped() {
			return hadSession
		}
		*attempt++
	}
}

func (c *Connector) waitSessionEnd(sess *session, events <-chan tunnel.Message, errc <-chan error) bool {
	select {
	case <-events:
		sess.setID(0)
		return true
	case <-errc:
		return false
	case <-c.stop:
		return false
	}
}

func (c *Connector) readRouter(sess *session, events chan<- tunnel.Message) error {
	rd := tunnel.NewReader(sess.conn)
	for {
		msg, err := rd.ReadMessage()
		if err != nil {
			return err
		}
		switch m := msg.(type) {
		case tunnel.Data:
			sess.touch()
			if id := sess.currentID(); id != 0 && m.Session == id {
				c.writeLocal(m.Payload)
			} else {
				c.addDrop()
			}
		case tunnel.Health:
			sess.touch()
		case tunnel.SessionOK, tunnel.SessionDeny, tunnel.Close:
			select {
			case events <- m:
			case <-c.stop:
				return io.EOF
			}
		}
	}
}

func (c *Connector) healthLoop(ctx context.Context, sess *session) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.clock.After(healthInterval):
			if err := sess.write(tunnel.Health{}); err != nil {
				return err
			}
		}
	}
}

func (c *Connector) watchDead(ctx context.Context, sess *session) error {
	timer := c.clock.After(deadAfter)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sess.alive:
			timer = c.clock.After(deadAfter)
		case <-timer:
			return errStale
		}
	}
}

func (s *session) currentID() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id
}

func (s *session) setID(id uint32) {
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
}

func (s *session) touch() {
	select {
	case s.alive <- struct{}{}:
	default:
	}
}

func (s *session) write(msg tunnel.Message) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return writeMsg(s.conn, msg)
}

func writeMsg(c net.Conn, msg tunnel.Message) error {
	wire, err := tunnel.Encode(msg)
	if err != nil {
		return err
	}
	return writeFull(c, wire)
}

func writeFull(c net.Conn, wire []byte) error {
	for len(wire) > 0 {
		n, err := c.Write(wire)
		if err != nil {
			return err
		}
		wire = wire[n:]
	}
	return nil
}
