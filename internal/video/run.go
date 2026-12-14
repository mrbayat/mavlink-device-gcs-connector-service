package video

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

// Run loads config and supervises WHEP→UDP forwarding until SIGINT/SIGTERM.
func Run(configPath string, stderr io.Writer) int {
	cfg, err := Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "video config: %v\n", err)
		return 2
	}
	if !cfg.Enabled {
		fmt.Fprintf(stderr, "video.enabled=false; exiting\n")
		return 0
	}
	sup, err := NewSupervisor(cfg, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "supervisor: %v\n", err)
		return 1
	}
	if err := runUntilStop(sup.Run); err != nil {
		fmt.Fprintf(stderr, "supervisor: %v\n", err)
		return 1
	}
	newLogger(stderr).event("event", "stopped")
	return 0
}

// runUntilSignal runs fn until SIGINT/SIGTERM (console use on every OS).
func runUntilSignal(fn func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return fn(ctx)
}

// errEndedUnasked is a supervisor that returned without being told to stop.
var errEndedUnasked = errors.New("video: supervisor ended without a stop request")

// superviseUntil runs fn until it returns or stop is closed. After a stop
// request it cancels fn and waits at most grace for it to return.
// requested reports whether the end was asked for; when it was not, err is
// never nil, so a service manager can treat it as a failure and restart.
func superviseUntil(stop <-chan struct{}, fn func(context.Context) error, grace time.Duration) (err error, requested bool) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(ctx) }()
	select {
	case err := <-done:
		if err == nil {
			err = errEndedUnasked
		}
		return err, false
	case <-stop:
		cancel()
		select {
		case <-done:
		case <-time.After(grace):
		}
		return nil, true
	}
}

// Check validates config, resolves the output host, probes whep_base_url, and may fetch a read token.
func Check(configPath string, stdout, stderr io.Writer) int {
	cfg, err := Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "OK config %s\n", configPath)
	fmt.Fprintf(stdout, "  whep=%s path=%s auth=%s\n", cfg.WHEPBaseURL, cfg.StreamPath, cfg.Auth.Mode)
	fmt.Fprintf(stdout, "  output=%s pt=%d\n", cfg.OutputAddr(), cfg.PayloadType)
	if !cfg.OutputIsLoopback() {
		fmt.Fprintf(stdout, "WARN output host is not loopback (%s); invariant I7 prefers 127.0.0.1\n", cfg.OutputHost)
	}

	if _, err := net.ResolveUDPAddr("udp", cfg.OutputAddr()); err != nil {
		fmt.Fprintf(stderr, "FAIL resolve output: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "OK resolve %s\n", cfg.OutputAddr())

	client, err := whepHTTPClient(cfg.Auth, cfg.WHEPBaseURL)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL whep client: %v\n", err)
		return 1
	}
	client.Timeout = 5 * time.Second
	req, err := http.NewRequest(http.MethodGet, cfg.WHEPBaseURL, nil)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL whep request: %v\n", err)
		return 1
	}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL whep reachability: %v\n", err)
		return 1
	}
	_ = resp.Body.Close()
	fmt.Fprintf(stdout, "OK whep_base_url HTTP %d\n", resp.StatusCode)

	if cfg.Auth.Mode == AuthModeToken {
		if code := checkToken(cfg, stdout, stderr); code != 0 {
			return code
		}
	} else {
		fmt.Fprintf(stdout, "OK auth mode=none (DEV ONLY; skipped token request)\n")
	}
	fmt.Fprintf(stdout, "CHECK: PASS\n")
	return 0
}

func checkToken(cfg *File, stdout, stderr io.Writer) int {
	log := newLogger(io.Discard)
	client := newTokenClient(cfg.Auth, log)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Auth.Timeout+time.Second)
	defer cancel()
	_, err := client.Fetch(ctx, tokenActionRead, cfg.StreamPath)
	switch {
	case err == nil:
		fmt.Fprintf(stdout, "OK token read HTTP 200\n")
		return 0
	case errors.Is(err, ErrTokenDenied):
		fmt.Fprintf(stderr, "FAIL token read HTTP 403 (denied)\n")
		return 1
	case errors.Is(err, ErrTokenUnavailable):
		fmt.Fprintf(stderr, "FAIL token read HTTP 503 (unavailable)\n")
		return 1
	default:
		fmt.Fprintf(stderr, "FAIL token read: %v\n", err)
		return 1
	}
}

// DefaultConfigPath is the conventional live config location.
func DefaultConfigPath() string {
	if p := os.Getenv("GCS_CONNECTOR_VIDEO_CONFIG"); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml`
	}
	return "configs/connector-video.yaml"
}
