package video

import (
	"context"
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
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	sup := NewSupervisor(cfg, stderr)
	if err := sup.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "supervisor: %v\n", err)
		return 1
	}
	newLogger(stderr).event("event", "stopped")
	return 0
}

// Check validates config, resolves the output host, and probes whep_base_url.
func Check(configPath string, stdout, stderr io.Writer) int {
	cfg, err := Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "OK config %s\n", configPath)
	fmt.Fprintf(stdout, "  whep=%s path=%s\n", cfg.WHEPBaseURL, cfg.StreamPath)
	fmt.Fprintf(stdout, "  output=%s pt=%d\n", cfg.OutputAddr(), cfg.PayloadType)
	if !cfg.OutputIsLoopback() {
		fmt.Fprintf(stdout, "WARN output host is not loopback (%s); invariant I7 prefers 127.0.0.1\n", cfg.OutputHost)
	}

	if _, err := net.ResolveUDPAddr("udp", cfg.OutputAddr()); err != nil {
		fmt.Fprintf(stderr, "FAIL resolve output: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "OK resolve %s\n", cfg.OutputAddr())

	client := &http.Client{Timeout: 5 * time.Second}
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
	fmt.Fprintf(stdout, "CHECK: PASS\n")
	return 0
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
