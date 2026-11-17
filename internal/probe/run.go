package probe

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/bluenviron/gomavlib/v3"
	"github.com/bluenviron/gomavlib/v3/pkg/dialects/ardupilotmega"
)

// Config configures a probe run.
type Config struct {
	Addr          string
	SysID         byte
	CompID        byte
	TargetSysID   byte // 0 = first autopilot HEARTBEAT
	RateHz        float64
	Duration      time.Duration
	Timeout       time.Duration
	Label         string
	OutJSON       string
	OutCSV        string
	LiveEvery     time.Duration
	HeartbeatWait time.Duration
	Clock         Clock
	Stdout        io.Writer
	Stderr        io.Writer
}

// Run connects over TCP, waits for HEARTBEAT, sends TIMESYNC, writes report.
func Run(ctx context.Context, cfg Config) (Report, error) {
	if cfg.Clock == nil {
		cfg.Clock = RealClock()
	}
	if cfg.Stdout == nil {
		cfg.Stdout = os.Stdout
	}
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	if cfg.SysID == 0 {
		cfg.SysID = 254
	}
	if cfg.CompID == 0 {
		cfg.CompID = 190
	}
	if cfg.RateHz <= 0 {
		cfg.RateHz = 10
	}
	if cfg.Duration <= 0 {
		cfg.Duration = 5 * time.Minute
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Second
	}
	if cfg.LiveEvery <= 0 {
		cfg.LiveEvery = 5 * time.Second
	}
	if cfg.HeartbeatWait <= 0 {
		cfg.HeartbeatWait = 30 * time.Second
	}

	// gomavlib defaults: HeartbeatPeriod=5s and the ticker does NOT fire immediately
	// (node_heartbeat.go waits for the first tick). We need an immediate GCS HEARTBEAT
	// so SITL (via Agent UDP client) sees a first packet, plus 1 Hz thereafter.
	node := &gomavlib.Node{
		Endpoints: []gomavlib.EndpointConf{
			&gomavlib.EndpointTCPClient{Address: cfg.Addr},
		},
		Dialect:             ardupilotmega.Dialect,
		OutVersion:          gomavlib.V2,
		OutSystemID:         cfg.SysID,
		OutComponentID:      cfg.CompID,
		HeartbeatDisable:    false,
		HeartbeatPeriod:     time.Second,
		HeartbeatSystemType: int(ardupilotmega.MAV_TYPE_GCS),
	}
	if err := node.Initialize(); err != nil {
		return Report{}, fmt.Errorf("probe: node init: %w", err)
	}
	defer node.Close()

	hb := GCSHeartbeat()
	if err := node.WriteMessageAll(hb); err != nil {
		return Report{}, fmt.Errorf("probe: immediate HEARTBEAT: %w", err)
	}
	fmt.Fprintf(cfg.Stdout, "probe: sent immediate HEARTBEAT type=%s sysid=%d compid=%d (then 1 Hz via gomavlib)\n",
		hb.Type.String(), cfg.SysID, cfg.CompID)

	target, err := waitHeartbeat(ctx, node, cfg.TargetSysID, cfg.HeartbeatWait, cfg.Clock, cfg.Stderr)
	if err != nil {
		return Report{}, err
	}
	fmt.Fprintf(cfg.Stdout, "probe: locked target sysid=%d compid=%d autopilot=%s mav_type=%s\n",
		target.SystemID, target.ComponentID, target.Autopilot, target.MAVType)

	matcher := NewMatcher(cfg.Timeout, cfg.Clock)
	start := cfg.Clock.Now().UTC()
	runCtx, cancel := context.WithTimeout(ctx, cfg.Duration)
	defer cancel()

	interval := time.Duration(float64(time.Second) / cfg.RateHz)
	sendTick := cfg.Clock.NewTicker(interval)
	defer sendTick.Stop()
	expireTick := cfg.Clock.NewTicker(200 * time.Millisecond)
	defer expireTick.Stop()
	liveTick := cfg.Clock.NewTicker(cfg.LiveEvery)
	defer liveTick.Stop()

	events := node.Events()
	done := false
	for !done {
		select {
		case <-runCtx.Done():
			done = true
		case <-sendTick.C():
			ts1 := cfg.Clock.MonotonicNano()
			matcher.Track(ts1)
			msg := &ardupilotmega.MessageTimesync{
				Tc1: 0,
				Ts1: ts1,
			}
			if err := node.WriteMessageAll(msg); err != nil {
				fmt.Fprintf(cfg.Stderr, "probe: write TIMESYNC: %v\n", err)
			}
		case <-expireTick.C():
			matcher.ExpireLost()
		case <-liveTick.C():
			sent, lost, samples := matcher.Snapshot()
			rtts := make([]float64, 0, len(samples))
			for _, s := range samples {
				rtts = append(rtts, s.RTTMs)
			}
			fmt.Fprintf(cfg.Stdout, "live sent=%d recv=%d lost=%d p50=%.2f p95=%.2f p99=%.2f max=%.2f ms\n",
				sent, len(samples), lost,
				Percentile(rtts, 50), Percentile(rtts, 95), Percentile(rtts, 99),
				func() float64 {
					if len(rtts) == 0 {
						return 0
					}
					m := rtts[0]
					for _, v := range rtts[1:] {
						if v > m {
							m = v
						}
					}
					return m
				}())
		case evt, ok := <-events:
			if !ok {
				done = true
				break
			}
			frm, ok := evt.(*gomavlib.EventFrame)
			if !ok {
				continue
			}
			if msg, ok := frm.Message().(*ardupilotmega.MessageTimesync); ok {
				handleTimesync(matcher, msg, cfg.Clock.Now())
			}
		}
	}

	sent, lost, samples := matcher.Finalize()
	end := cfg.Clock.Now().UTC()
	report := BuildReport(cfg.Label, start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), target, sent, lost, samples)

	printHuman(cfg.Stdout, report)
	if cfg.OutJSON != "" {
		if err := writeJSON(cfg.OutJSON, report); err != nil {
			return report, err
		}
	}
	if cfg.OutCSV != "" {
		if err := writeCSV(cfg.OutCSV, samples); err != nil {
			return report, err
		}
	}
	return report, nil
}

func handleTimesync(m *Matcher, msg *ardupilotmega.MessageTimesync, now time.Time) {
	// Ignore vehicle-initiated requests (tc1 == 0).
	if msg.Tc1 == 0 {
		return
	}
	_, _ = m.MatchReply(msg.Ts1, now)
}

func waitHeartbeat(ctx context.Context, node *gomavlib.Node, wantSys byte, wait time.Duration, clock Clock, stderr io.Writer) (TargetIdentity, error) {
	deadline := clock.Now().Add(wait)
	for {
		if clock.Now().After(deadline) {
			return TargetIdentity{}, fmt.Errorf("probe: timeout waiting for HEARTBEAT")
		}
		select {
		case <-ctx.Done():
			return TargetIdentity{}, ctx.Err()
		case evt, ok := <-node.Events():
			if !ok {
				return TargetIdentity{}, fmt.Errorf("probe: node closed while waiting for HEARTBEAT")
			}
			frm, ok := evt.(*gomavlib.EventFrame)
			if !ok {
				continue
			}
			hb, ok := frm.Message().(*ardupilotmega.MessageHeartbeat)
			if !ok {
				continue
			}
			sys := frm.SystemID()
			comp := frm.ComponentID()
			if wantSys != 0 {
				if sys != wantSys {
					continue
				}
			} else if hb.Type == ardupilotmega.MAV_TYPE_GCS || hb.Type == ardupilotmega.MAV_TYPE_ONBOARD_CONTROLLER {
				continue
			}
			id := TargetIdentity{
				SystemID:    sys,
				ComponentID: comp,
				Autopilot:   hb.Autopilot.String(),
				MAVType:     hb.Type.String(),
			}
			fmt.Fprintf(stderr, "probe: HEARTBEAT locked sysid=%d compid=%d autopilot=%s mav_type=%s\n",
				id.SystemID, id.ComponentID, id.Autopilot, id.MAVType)
			return id, nil
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func printHuman(w io.Writer, r Report) {
	fmt.Fprintf(w, "\n=== mavlink-probe %s ===\n", r.Label)
	fmt.Fprintf(w, "target sysid=%d compid=%d autopilot=%s mav_type=%s\n",
		r.Target.SystemID, r.Target.ComponentID, r.Target.Autopilot, r.Target.MAVType)
	fmt.Fprintf(w, "start=%s end=%s\n", r.StartUTC, r.EndUTC)
	fmt.Fprintf(w, "sent=%d received=%d lost=%d loss=%.3f%%\n", r.Sent, r.Received, r.Lost, r.LossPct)
	fmt.Fprintf(w, "rtt_ms min=%.3f p50=%.3f p90=%.3f p95=%.3f p99=%.3f p99.9=%.3f max=%.3f mean=%.3f stddev=%.3f jitter=%.3f\n",
		r.MinMs, r.P50Ms, r.P90Ms, r.P95Ms, r.P99Ms, r.P999Ms, r.MaxMs, r.MeanMs, r.StddevMs, r.JitterMs)
}

func writeJSON(path string, r Report) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

func writeCSV(path string, samples []Sample) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"seq", "sent_ns", "rtt_ms"})
	for _, s := range samples {
		_ = w.Write([]string{
			fmt.Sprintf("%d", s.Seq),
			fmt.Sprintf("%d", s.SentNS),
			fmt.Sprintf("%.6f", s.RTTMs),
		})
	}
	w.Flush()
	return w.Error()
}
