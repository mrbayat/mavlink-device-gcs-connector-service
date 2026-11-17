package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mavlink-device-gcs-connector-service/internal/probe"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:5760", "TCP address (Connector listen or SITL)")
	sysid := flag.Uint("sysid", 254, "local MAVLink system id")
	compid := flag.Uint("compid", 190, "local MAVLink component id")
	target := flag.Uint("target-sysid", 0, "vehicle system id (0 = first autopilot HEARTBEAT)")
	rate := flag.Float64("rate", 10, "TIMESYNC request rate (Hz)")
	duration := flag.Duration("duration", 5*time.Minute, "measurement duration")
	timeout := flag.Duration("timeout", 2*time.Second, "per-request reply timeout")
	label := flag.String("label", "probe", "label stored in the JSON report")
	out := flag.String("out", "", "write final JSON report to this path")
	csvPath := flag.String("csv", "", "optional CSV of every sample (seq,sent_ns,rtt_ms)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	_, err := probe.Run(ctx, probe.Config{
		Addr:        *addr,
		SysID:       byte(*sysid),
		CompID:      byte(*compid),
		TargetSysID: byte(*target),
		RateHz:      *rate,
		Duration:    *duration,
		Timeout:     *timeout,
		Label:       *label,
		OutJSON:     *out,
		OutCSV:      *csvPath,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "mavlink-probe: %v\n", err)
		os.Exit(1)
	}
}
