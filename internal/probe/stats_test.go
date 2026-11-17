package probe

import (
	"math"
	"testing"
)

func TestPercentile(t *testing.T) {
	vals := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	if got := Percentile(vals, 50); got != 50 {
		t.Fatalf("p50=%v", got)
	}
	if got := Percentile(vals, 90); got != 90 {
		t.Fatalf("p90=%v", got)
	}
	if got := Percentile(vals, 99); got != 100 {
		t.Fatalf("p99=%v", got)
	}
	if got := Percentile(nil, 50); got != 0 {
		t.Fatalf("empty=%v", got)
	}
}

func TestJitterMASD(t *testing.T) {
	vals := []float64{10, 12, 11, 15}
	// |2|+|1|+|4| / 3 = 7/3
	want := 7.0 / 3.0
	got := JitterMASD(vals)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("jitter=%v want=%v", got, want)
	}
	if JitterMASD([]float64{1}) != 0 {
		t.Fatal("single sample")
	}
}

func TestBuildReport(t *testing.T) {
	samples := []Sample{
		{Seq: 1, SentNS: 1, RTTMs: 10},
		{Seq: 2, SentNS: 2, RTTMs: 20},
		{Seq: 3, SentNS: 3, RTTMs: 30},
	}
	r := BuildReport("m1", "a", "b", TargetIdentity{SystemID: 1, ComponentID: 1, Autopilot: "ARDUPILOTMEGA", MAVType: "QUADROTOR"}, 4, 1, samples)
	if r.Sent != 4 || r.Lost != 1 || r.Received != 3 {
		t.Fatalf("counters %+v", r)
	}
	if math.Abs(r.LossPct-25) > 1e-9 {
		t.Fatalf("loss=%v", r.LossPct)
	}
	if r.MeanMs != 20 {
		t.Fatalf("mean=%v", r.MeanMs)
	}
	if r.P50Ms != 20 {
		t.Fatalf("p50=%v", r.P50Ms)
	}
}
