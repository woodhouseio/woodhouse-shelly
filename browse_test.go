package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// calls records when browse was called.
type calls struct {
	mu sync.Mutex
	at []time.Time
}

func (c *calls) add() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = append(c.at, time.Now())
	return len(c.at)
}

func (c *calls) times() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Time(nil), c.at...)
}

func run(t *testing.T, d time.Duration, browse func(context.Context) error, minRetry, maxRetry time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	done := make(chan struct{})
	go func() {
		browseLoop(ctx, browse, minRetry, maxRetry)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d + time.Second):
		t.Fatal("browseLoop did not return after ctx was cancelled")
	}
}

func TestBrowseLoopBacksOffOnFailure(t *testing.T) {
	var c calls
	fail := func(context.Context) error { c.add(); return errors.New("no multicast") }
	run(t, 350*time.Millisecond, fail, 20*time.Millisecond, 80*time.Millisecond)

	// Waits of 20, 40, 80, 80 ms...: about 6 calls in 350 ms, not thousands.
	at := c.times()
	if len(at) < 3 || len(at) > 8 {
		t.Fatalf("got %d calls in 350ms, want 3-8", len(at))
	}
	for i := 1; i < len(at); i++ {
		want := min(20*time.Millisecond<<(i-1), 80*time.Millisecond)
		if gap := at[i].Sub(at[i-1]); gap < want-5*time.Millisecond {
			t.Errorf("gap before call %d = %s, want at least %s", i+1, gap, want)
		}
	}
}

func TestBrowseLoopResetsAfterSuccess(t *testing.T) {
	var c calls
	// Fail, fail, succeed (taking 10 ms as a real browse takes a while),
	// then fail: the wait after the success starts again from the minimum.
	browse := func(ctx context.Context) error {
		switch c.add() {
		case 3:
			time.Sleep(10 * time.Millisecond)
			return nil
		case 1, 2, 4:
			return errors.New("fail")
		default:
			<-ctx.Done()
			return nil
		}
	}
	run(t, 400*time.Millisecond, browse, 30*time.Millisecond, time.Second)

	at := c.times()
	if len(at) < 5 {
		t.Fatalf("got %d calls, want at least 5", len(at))
	}
	if gap := at[2].Sub(at[1]); gap < 55*time.Millisecond {
		t.Errorf("second wait = %s, want about 60ms (doubled)", gap)
	}
	if gap := at[4].Sub(at[3]); gap > 50*time.Millisecond {
		t.Errorf("wait after a success = %s, want about 30ms (reset)", gap)
	}
}

func TestBrowseLoopStopsWhileWaiting(t *testing.T) {
	fail := func(context.Context) error { return errors.New("fail") }
	start := time.Now()
	run(t, 50*time.Millisecond, fail, time.Hour, time.Hour)
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("browseLoop took %s to stop", took)
	}
}
