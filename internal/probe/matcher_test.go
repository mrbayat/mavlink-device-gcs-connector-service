package probe

import (
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (f *fakeClock) Now() time.Time                   { return f.now }
func (f *fakeClock) MonotonicNano() int64             { return f.now.UnixNano() }
func (f *fakeClock) Since(t time.Time) time.Duration  { return f.now.Sub(t) }
func (f *fakeClock) NewTicker(d time.Duration) Ticker { return nil }
func (f *fakeClock) NewTimer(d time.Duration) Timer   { return nil }
func (f *fakeClock) advance(d time.Duration)          { f.now = f.now.Add(d) }

func TestMatchReplyByTs1(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	m := NewMatcher(2*time.Second, clk)
	seq := m.Track(100)
	if seq != 1 {
		t.Fatalf("seq=%d", seq)
	}
	clk.advance(15 * time.Millisecond)
	s, ok := m.MatchReply(100, clk.Now())
	if !ok {
		t.Fatal("expected match")
	}
	if s.Seq != 1 || s.RTTMs < 14.9 || s.RTTMs > 15.1 {
		t.Fatalf("sample=%+v", s)
	}
	if _, ok := m.MatchReply(100, clk.Now()); ok {
		t.Fatal("double match")
	}
	if _, ok := m.MatchReply(999, clk.Now()); ok {
		t.Fatal("unknown ts1")
	}
}

func TestExpireLostAndFinalize(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	m := NewMatcher(2*time.Second, clk)
	m.Track(1)
	m.Track(2)
	clk.advance(500 * time.Millisecond)
	m.MatchReply(1, clk.Now())
	clk.advance(2 * time.Second)
	if n := m.ExpireLost(); n != 1 {
		t.Fatalf("expired=%d", n)
	}
	sent, lost, samples := m.Finalize()
	if sent != 2 || lost != 1 || len(samples) != 1 {
		t.Fatalf("sent=%d lost=%d samples=%d", sent, lost, len(samples))
	}
}

func TestIgnoresVehicleInitiatedConceptually(t *testing.T) {
	// Vehicle-initiated TIMESYNC has tc1==0 on the wire when it is a request;
	// the runner must not call MatchReply for those. Matcher itself only sees replies.
	clk := &fakeClock{now: time.Unix(0, 0)}
	m := NewMatcher(time.Second, clk)
	m.Track(42)
	if _, ok := m.MatchReply(0, clk.Now()); ok {
		t.Fatal("ts1=0 should not match tracked 42")
	}
	sent, lost, samples := m.Snapshot()
	if sent != 1 || lost != 0 || len(samples) != 0 {
		t.Fatalf("unexpected state sent=%d lost=%d n=%d", sent, lost, len(samples))
	}
}
