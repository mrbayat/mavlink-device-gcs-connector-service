package video

import "time"

// clock abstracts time for the reorder buffer (real or fake in tests).
type clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) clockTimer
}

type clockTimer interface {
	Stop() bool
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) AfterFunc(d time.Duration, f func()) clockTimer {
	return time.AfterFunc(d, f)
}

// fakeClock is a manual clock for reorder unit tests (no sleeps).
type fakeClock struct {
	now    time.Time
	timers []*fakeTimer
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) AfterFunc(d time.Duration, f func()) clockTimer {
	t := &fakeTimer{deadline: c.now.Add(d), f: f, clock: c}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
	for {
		var next *fakeTimer
		for _, t := range c.timers {
			if t == nil || t.stopped || t.fired {
				continue
			}
			if !t.deadline.After(c.now) {
				if next == nil || t.deadline.Before(next.deadline) {
					next = t
				}
			}
		}
		if next == nil {
			return
		}
		next.fired = true
		next.f()
	}
}

type fakeTimer struct {
	deadline time.Time
	f        func()
	clock    *fakeClock
	stopped  bool
	fired    bool
}

func (t *fakeTimer) Stop() bool {
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}
