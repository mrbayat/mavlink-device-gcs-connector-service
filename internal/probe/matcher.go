package probe

import (
	"sync"
	"time"
)

// Pending tracks an outstanding TIMESYNC request keyed by ts1.
type Pending struct {
	Seq    uint64
	SentAt time.Time
	Ts1    int64
}

// Matcher matches TIMESYNC replies (tc1 != 0) to outstanding requests by ts1.
type Matcher struct {
	mu       sync.Mutex
	pending  map[int64]Pending
	timeout  time.Duration
	clock    Clock
	nextSeq  uint64
	sent     uint64
	lost     uint64
	samples  []Sample
}

// NewMatcher creates a request/reply matcher.
func NewMatcher(timeout time.Duration, clock Clock) *Matcher {
	if clock == nil {
		clock = RealClock()
	}
	return &Matcher{
		pending: make(map[int64]Pending),
		timeout: timeout,
		clock:   clock,
	}
}

// Track records a new request with the given ts1 (monotonic ns).
func (m *Matcher) Track(ts1 int64) (seq uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSeq++
	seq = m.nextSeq
	m.sent++
	m.pending[ts1] = Pending{Seq: seq, SentAt: m.clock.Now(), Ts1: ts1}
	return seq
}

// MatchReply returns a sample if ts1 matches a pending request. Ignores unknown ts1.
func (m *Matcher) MatchReply(ts1 int64, receivedAt time.Time) (Sample, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[ts1]
	if !ok {
		return Sample{}, false
	}
	delete(m.pending, ts1)
	rtt := receivedAt.Sub(p.SentAt).Seconds() * 1000
	s := Sample{Seq: p.Seq, SentNS: ts1, RTTMs: rtt}
	m.samples = append(m.samples, s)
	return s, true
}

// ExpireLost marks pending requests older than timeout as lost.
func (m *Matcher) ExpireLost() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock.Now()
	n := 0
	for ts1, p := range m.pending {
		if now.Sub(p.SentAt) >= m.timeout {
			delete(m.pending, ts1)
			m.lost++
			n++
		}
	}
	return n
}

// Snapshot returns counters and a copy of completed samples.
func (m *Matcher) Snapshot() (sent, lost uint64, samples []Sample) {
	m.mu.Lock()
	defer m.mu.Unlock()
	samples = append([]Sample(nil), m.samples...)
	return m.sent, m.lost, samples
}

// Finalize expires remaining pending as lost and returns the final snapshot.
func (m *Matcher) Finalize() (sent, lost uint64, samples []Sample) {
	m.ExpireLost()
	m.mu.Lock()
	defer m.mu.Unlock()
	for ts1 := range m.pending {
		delete(m.pending, ts1)
		m.lost++
	}
	samples = append([]Sample(nil), m.samples...)
	return m.sent, m.lost, samples
}
