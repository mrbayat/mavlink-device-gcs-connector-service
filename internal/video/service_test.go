package video

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSuperviseUntilStopCancelsAndReportsRequested(t *testing.T) {
	stop := make(chan struct{})
	cancelled := make(chan struct{})
	fn := func(ctx context.Context) error {
		<-ctx.Done()
		close(cancelled)
		return nil
	}
	type res struct {
		err       error
		requested bool
	}
	out := make(chan res, 1)
	go func() {
		err, requested := superviseUntil(stop, fn, time.Second)
		out <- res{err, requested}
	}()
	close(stop)
	select {
	case r := <-out:
		if r.err != nil || !r.requested {
			t.Fatalf("err=%v requested=%v", r.err, r.requested)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not return after stop")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("supervisor context was not cancelled")
	}
}

func TestSuperviseUntilReturnsFailureWhenSupervisorEndsUnasked(t *testing.T) {
	boom := errors.New("boom")
	err, requested := superviseUntil(make(chan struct{}), func(context.Context) error { return boom }, time.Second)
	if !errors.Is(err, boom) || requested {
		t.Fatalf("err=%v requested=%v", err, requested)
	}
	err, requested = superviseUntil(make(chan struct{}), func(context.Context) error { return nil }, time.Second)
	if !errors.Is(err, errEndedUnasked) || requested {
		t.Fatalf("nil return must be a failure: err=%v requested=%v", err, requested)
	}
}

func TestSuperviseUntilDoesNotHangOnStuckSupervisor(t *testing.T) {
	stop := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	fn := func(context.Context) error { <-release; return nil }
	close(stop)
	start := time.Now()
	err, requested := superviseUntil(stop, fn, 50*time.Millisecond)
	if err != nil || !requested {
		t.Fatalf("err=%v requested=%v", err, requested)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("waited %s, grace was 50ms", d)
	}
}
