package video

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"
)

const iceDisconnectGrace = 2 * time.Second

// Supervisor reconnects WHEP sessions and forwards RTP to the local UDP HUD port.
type Supervisor struct {
	cfg  *File
	log  *logger
	whep *WHEPClient

	reconnects atomic.Uint64
	session    atomic.Pointer[Session]
	out        *streamOutput
}

func NewSupervisor(cfg *File, stderr io.Writer) (*Supervisor, error) {
	log := newLogger(stderr)
	whep, err := newWHEPClient(cfg, log)
	if err != nil {
		return nil, err
	}
	if cfg.Auth.Mode == AuthModeNone {
		log.event("event", "auth_disabled", "note", "DEV ONLY")
	} else if u, err := url.Parse(cfg.WHEPBaseURL); err == nil && u.Scheme == "http" {
		log.event("event", "warn_plaintext_whep", "note", "token sent over plaintext HTTP")
	}
	return &Supervisor{
		cfg:  cfg,
		log:  log,
		whep: whep,
		out:  newStreamOutputWith(cfg.ReorderWindow, cfg.ReorderMaxPackets, realClock{}),
	}, nil
}

func (s *Supervisor) Reconnects() uint64 { return s.reconnects.Load() }

func (s *Supervisor) current() *Session { return s.session.Load() }

// Run opens the UDP output socket and loops sessions until ctx is cancelled.
func (s *Supervisor) Run(ctx context.Context) error {
	if !s.cfg.OutputIsLoopback() {
		s.log.event("event", "warn_non_loopback", "host", s.cfg.OutputHost,
			"note", "invariant_I7_prefers_127.0.0.1")
	}
	raddr, err := net.ResolveUDPAddr("udp", s.cfg.OutputAddr())
	if err != nil {
		return fmt.Errorf("resolve output: %w", err)
	}
	udp, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return fmt.Errorf("dial udp: %w", err)
	}
	defer udp.Close()
	s.log.event("event", "udp_ready", "addr", s.cfg.OutputAddr(), "pt", strconv.Itoa(int(s.cfg.PayloadType)))

	statusTick := time.NewTicker(s.cfg.StatusInterval)
	defer statusTick.Stop()
	go s.statusLoop(ctx, statusTick)

	attempt := 0
	for {
		if ctx.Err() != nil {
			return nil
		}
		sess := newSession(s.cfg, s.whep, s.log, udp, s.out)
		s.session.Store(sess)
		s.log.event("event", "session_start", "attempt", strconv.Itoa(attempt), "whep", s.cfg.WHEPURL())

		sessCtx, cancel := context.WithCancel(ctx)
		go watchNoMedia(sessCtx, cancel, sess, s.cfg.NoMediaTimeout)

		err := sess.Run(sessCtx)
		cancel()
		s.session.Store(nil)

		if ctx.Err() != nil {
			return nil
		}
		s.reconnects.Add(1)
		if sess.StableFor(backoffReset) {
			attempt = 0
		}
		reason := "unknown"
		if err != nil {
			reason = sessionEndReason(err)
		}
		delay := backoffDelay(attempt, randUnit())
		s.log.event("event", "session_end", "reason", reason,
			"reconnect", strconv.FormatUint(s.reconnects.Load(), 10),
			"backoff", delay.String())
		attempt++
		if !sleepCtx(ctx, delay) {
			return nil
		}
	}
}

func sessionEndReason(err error) string {
	switch {
	case errors.Is(err, ErrUnauthorized), errors.Is(err, ErrTokenDenied):
		return "unauthorized"
	case errors.Is(err, ErrStreamOffline):
		return "stream offline"
	case errors.Is(err, ErrTokenUnavailable):
		return "token_unavailable"
	default:
		return err.Error()
	}
}

func (s *Supervisor) statusLoop(ctx context.Context, tick *time.Ticker) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.emitStatus()
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func watchNoMedia(ctx context.Context, cancel context.CancelFunc, sess *Session, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			last := sess.LastPacketUnixNano()
			if last == 0 {
				continue
			}
			if time.Since(time.Unix(0, last)) > timeout {
				cancel()
				return
			}
		}
	}
}

func (s *Supervisor) emitStatus() {
	sess := s.current()
	state := string(StateBackoff)
	ice := ""
	var pkts, bytes, gaps, sendErr uint64
	var nacks uint32
	pair := ""
	age := ""
	var recovered, lost, lateDropped, reorderDepth uint64
	if sess != nil {
		state = string(sess.State())
		ice = sess.ICEState()
		pkts, bytes, gaps, sendErr = sess.SwapInterval()
		nacks, pair = sess.IntervalExtras()
		recovered, lost, lateDropped, reorderDepth = sess.IntervalReorder()
		if n := sess.LastPacketUnixNano(); n > 0 {
			age = time.Since(time.Unix(0, n)).Round(time.Millisecond).String()
		}
	}
	sec := s.cfg.StatusInterval.Seconds()
	if sec <= 0 {
		sec = 1
	}
	authMode := AuthModeNone
	var tokenErrs uint64
	if s.whep != nil && s.whep.tokens != nil {
		authMode = s.whep.tokens.Mode()
		tokenErrs = s.whep.tokens.SwapErrors()
	} else if s.cfg != nil {
		authMode = s.cfg.Auth.Mode
	}
	s.log.event(
		"event", "status",
		"state", state,
		"packets_per_s", fmt.Sprintf("%.1f", float64(pkts)/sec),
		"bytes_per_s", fmt.Sprintf("%.0f", float64(bytes)/sec),
		"seq_gaps", strconv.FormatUint(gaps, 10),
		"send_errors", strconv.FormatUint(sendErr, 10),
		"nacks_sent", strconv.FormatUint(uint64(nacks), 10),
		"recovered", strconv.FormatUint(recovered, 10),
		"lost", strconv.FormatUint(lost, 10),
		"late_dropped", strconv.FormatUint(lateDropped, 10),
		"reorder_max_depth", strconv.FormatUint(reorderDepth, 10),
		"dropped_foreign", strconv.FormatUint(s.out.SwapDropped(), 10),
		"reconnects", strconv.FormatUint(s.reconnects.Load(), 10),
		"ice", ice,
		"ice_pair", pair,
		"since_last_packet", age,
		"auth", authMode,
		"token_errors", strconv.FormatUint(tokenErrs, 10),
	)
}
