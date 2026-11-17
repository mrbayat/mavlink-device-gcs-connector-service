package probe

import (
	"math"
	"sort"
)

// Sample is one completed TIMESYNC round trip.
type Sample struct {
	Seq    uint64
	SentNS int64
	RTTMs  float64
}

// TargetIdentity is the vehicle HEARTBEAT the probe locked onto.
type TargetIdentity struct {
	SystemID    uint8  `json:"system_id"`
	ComponentID uint8  `json:"component_id"`
	Autopilot   string `json:"autopilot"`
	MAVType     string `json:"mav_type"`
}

// Report is the final measurement summary.
type Report struct {
	Label       string         `json:"label"`
	StartUTC    string         `json:"start_utc"`
	EndUTC      string         `json:"end_utc"`
	Target      TargetIdentity `json:"target"`
	Sent        uint64         `json:"sent"`
	Received    uint64         `json:"received"`
	Lost        uint64         `json:"lost"`
	LossPct     float64        `json:"loss_pct"`
	SampleCount int            `json:"sample_count"`
	MinMs       float64        `json:"min_ms"`
	P50Ms       float64        `json:"p50_ms"`
	P90Ms       float64        `json:"p90_ms"`
	P95Ms       float64        `json:"p95_ms"`
	P99Ms       float64        `json:"p99_ms"`
	P999Ms      float64        `json:"p99_9_ms"`
	MaxMs       float64        `json:"max_ms"`
	MeanMs      float64        `json:"mean_ms"`
	StddevMs    float64        `json:"stddev_ms"`
	JitterMs    float64        `json:"jitter_ms"`
	RTTMs       []float64      `json:"-"`
}

// Percentile returns the p-th percentile (0-100) of a sorted copy of values.
// Uses nearest-rank on a sorted ascending slice.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	if p <= 0 {
		return values[0]
	}
	if p >= 100 {
		return values[len(values)-1]
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	rank := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}

// Mean returns the arithmetic mean.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// StdDev returns the population standard deviation.
func StdDev(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	m := Mean(values)
	var sum float64
	for _, v := range values {
		d := v - m
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(values)))
}

// JitterMASD is the mean absolute successive difference of RTTs.
func JitterMASD(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(values); i++ {
		sum += math.Abs(values[i] - values[i-1])
	}
	return sum / float64(len(values)-1)
}

// BuildReport computes summary statistics from completed samples.
func BuildReport(label, startUTC, endUTC string, target TargetIdentity, sent, lost uint64, samples []Sample) Report {
	rtts := make([]float64, 0, len(samples))
	for _, s := range samples {
		rtts = append(rtts, s.RTTMs)
	}
	recv := uint64(len(samples))
	lossPct := 0.0
	if sent > 0 {
		lossPct = 100 * float64(lost) / float64(sent)
	}
	minMs := 0.0
	maxMs := 0.0
	if len(rtts) > 0 {
		sorted := append([]float64(nil), rtts...)
		sort.Float64s(sorted)
		minMs = sorted[0]
		maxMs = sorted[len(sorted)-1]
	}
	return Report{
		Label:       label,
		StartUTC:    startUTC,
		EndUTC:      endUTC,
		Target:      target,
		Sent:        sent,
		Received:    recv,
		Lost:        lost,
		LossPct:     lossPct,
		SampleCount: len(samples),
		MinMs:       minMs,
		P50Ms:       Percentile(rtts, 50),
		P90Ms:       Percentile(rtts, 90),
		P95Ms:       Percentile(rtts, 95),
		P99Ms:       Percentile(rtts, 99),
		P999Ms:      Percentile(rtts, 99.9),
		MaxMs:       maxMs,
		MeanMs:      Mean(rtts),
		StddevMs:    StdDev(rtts),
		JitterMs:    JitterMASD(rtts),
		RTTMs:       rtts,
	}
}
