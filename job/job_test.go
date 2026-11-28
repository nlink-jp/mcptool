package job

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func waitState[P any](t *testing.T, m *Manager[P], id string, want State) Snapshot[P] {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s, ok := m.Get(id); ok && s.State == want {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	s, _ := m.Get(id)
	t.Fatalf("job %s: state %s, want %s", id, s.State, want)
	return s
}

func block(release <-chan struct{}) Work[int] {
	return func(ctx context.Context, report func(int)) (any, error) {
		select {
		case <-release:
			return "done", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func TestDoneAndIDs(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	defer m.Stop()
	id, err := m.Submit("echo", 7, func(ctx context.Context, report func(int)) (any, error) { report(9); return "ok", nil })
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^job_[0-9a-f]{16}$`).MatchString(id) {
		t.Errorf("id %q", id)
	}
	s := waitState(t, m, id, Done)
	if s.Result != "ok" || s.Progress != 9 || s.Label != "echo" || s.StartedAt.IsZero() || s.FinishedAt.IsZero() {
		t.Errorf("%+v", s)
	}
	id2, _ := m.Submit("echo", 0, func(context.Context, func(int)) (any, error) { return nil, nil })
	if id2 == id {
		t.Error("ids repeat")
	}
}

// Design §9: a panic was the end of the process in five of six copies.
func TestPanicIsTheJobsFailure(t *testing.T) {
	var logs strings.Builder
	m := New[int](Options{Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	defer m.Stop()
	id, _ := m.Submit("boom", 0, func(context.Context, func(int)) (any, error) { panic("kaput\x01" + strings.Repeat("x", 300)) })
	s := waitState(t, m, id, Failed)
	if !strings.HasPrefix(s.Err.Error(), "panic: kaput?") || len(s.Err.Error()) > len("panic: ")+maxPanicBytes {
		t.Errorf("err %q", s.Err)
	}
	if !strings.Contains(logs.String(), "stack") {
		t.Error("no stack in the log")
	}
	next, _ := m.Submit("after", 0, func(context.Context, func(int)) (any, error) { return 1, nil })
	waitState(t, m, next, Done)
}

func TestFailedAndFIFO(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	defer m.Stop()
	var mu sync.Mutex
	var order []string
	for _, n := range []string{"a", "b", "c"} {
		n := n
		_, _ = m.Submit(n, 0, func(context.Context, func(int)) (any, error) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			return nil, nil
		})
	}
	id, _ := m.Submit("bad", 0, func(context.Context, func(int)) (any, error) { return nil, errors.New("no") })
	if s := waitState(t, m, id, Failed); s.Err.Error() != "no" {
		t.Errorf("err %v", s.Err)
	}
	if strings.Join(order, "") != "abc" {
		t.Errorf("order %v", order)
	}
}

// Design §9: after a cancellation, queued jobs stayed queued, and Submit after
// stopping never returned.
func TestStopSettlesTheQueueAndRefusesSubmits(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	release := make(chan struct{})
	running, _ := m.Submit("running", 0, block(release))
	waitState(t, m, running, Running)
	queued, _ := m.Submit("queued", 0, block(release))
	m.Stop()
	q, _ := m.Get(queued)
	if q.State != Cancelled || !q.CancelledBeforeStart || !errors.Is(q.Err, context.Canceled) {
		t.Errorf("queued %+v", q)
	}
	r := waitState(t, m, running, Cancelled)
	if r.CancelledBeforeStart || !errors.Is(r.Err, context.Canceled) || !strings.Contains(r.Err.Error(), "while it ran") {
		t.Errorf("running %+v", r)
	}
	start := time.Now()
	if _, err := m.Submit("late", 0, block(release)); !errors.Is(err, ErrStopped) || time.Since(start) > time.Second {
		t.Errorf("late submit %v after %v", err, time.Since(start))
	}
	if !m.Wait(5 * time.Second) {
		t.Error("Wait")
	}
	m.Stop() // twice is fine
}

// Design §9: a job taken from the queue as the server stopped was recorded as
// cancelled "while it ran" though it never ran.
func TestCancelledRightAfterDequeue(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	hit := make(chan struct{})
	m.afterDequeue = func() { m.Stop(); close(hit) }
	ran := false
	id, _ := m.Submit("x", 0, func(context.Context, func(int)) (any, error) { ran = true; return nil, nil })
	<-hit
	s := waitState(t, m, id, Cancelled)
	if !s.CancelledBeforeStart || ran {
		t.Errorf("%+v ran=%v", s, ran)
	}
}

// Design §5: nil after a cancellation means the work finished.
func TestNilAfterCancellationIsDone(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	started := make(chan struct{})
	id, _ := m.Submit("x", 0, func(ctx context.Context, _ func(int)) (any, error) {
		close(started)
		<-ctx.Done()
		return "finished anyway", nil
	})
	<-started
	m.Stop()
	if s := waitState(t, m, id, Done); s.Result != "finished anyway" {
		t.Errorf("%+v", s)
	}
}

// Design §9: no bound in video-studio and voice-studio; the trio made the
// 129th submit wait. Now it is refused at once.
func TestMaxLive(t *testing.T) {
	m := New[int](Options{MaxLive: 2, Logger: quiet()})
	defer m.Stop()
	release := make(chan struct{})
	defer close(release)
	for i := 0; i < 2; i++ {
		if _, err := m.Submit("x", 0, block(release)); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if _, err := m.Submit("x", 0, block(release)); !errors.Is(err, ErrTooMany) || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	if New[int](Options{}).opts.MaxLive != 128 {
		t.Error("default MaxLive")
	}
}

func TestUnboundedRunsAtOnce(t *testing.T) {
	m := New[int](Options{Unbounded: true, Logger: quiet()})
	defer m.Stop()
	release := make(chan struct{})
	a, _ := m.Submit("a", 0, block(release))
	b, _ := m.Submit("b", 0, block(release))
	waitState(t, m, a, Running)
	waitState(t, m, b, Running)
	close(release)
	waitState(t, m, a, Done)
	waitState(t, m, b, Done)
}

func TestRunners(t *testing.T) {
	m := New[int](Options{Runners: 2, Logger: quiet()})
	defer m.Stop()
	release := make(chan struct{})
	a, _ := m.Submit("a", 0, block(release))
	b, _ := m.Submit("b", 0, block(release))
	c, _ := m.Submit("c", 0, block(release))
	waitState(t, m, a, Running)
	waitState(t, m, b, Running)
	if s, _ := m.Get(c); s.State != Queued {
		t.Errorf("third with two runners: %s", s.State)
	}
	close(release)
	waitState(t, m, c, Done)
}

// Design §9: concurrent progress reports (voice-studio's lines run in
// parallel) are safe, and Get returns the last.
func TestConcurrentReports(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	defer m.Stop()
	id, _ := m.Submit("x", 0, func(ctx context.Context, report func(int)) (any, error) {
		var wg sync.WaitGroup
		for i := 1; i <= 50; i++ {
			wg.Add(1)
			go func(i int) { defer wg.Done(); report(i) }(i)
		}
		wg.Wait()
		report(1000)
		return nil, nil
	})
	if s := waitState(t, m, id, Done); s.Progress != 1000 {
		t.Errorf("progress %d", s.Progress)
	}
}

func TestKeepFinished(t *testing.T) {
	m := New[int](Options{KeepFinished: 2, Logger: quiet()})
	defer m.Stop()
	var ids []string
	for i := 0; i < 3; i++ {
		id, _ := m.Submit("x", 0, func(context.Context, func(int)) (any, error) { return nil, nil })
		waitState(t, m, id, Done)
		ids = append(ids, id)
	}
	if _, ok := m.Get(ids[0]); ok {
		t.Error("the earliest finished was kept")
	}
	if _, ok := m.Get(ids[2]); !ok {
		t.Error("the latest was dropped")
	}
}

func TestWaitTimesOut(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	release := make(chan struct{})
	defer close(release)
	_, _ = m.Submit("stuck", 0, func(ctx context.Context, _ func(int)) (any, error) { <-release; return nil, nil })
	if m.Wait(50 * time.Millisecond) {
		t.Error("Wait returned true with a job running")
	}
}

// Pre-release pass: Wait(0) on an idle manager raced its timer and said false
// 999 times in 1000; serve.Run calls Wait(0) when an earlier background used
// up the drain time.
func TestWaitZeroOnAnIdleManager(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	m.Stop()
	for i := 0; i < 1000; i++ {
		if !m.Wait(0) {
			t.Fatalf("Wait(0) said false on an idle manager (try %d)", i)
		}
	}
}

// Wait leaves nothing behind when it times out.
func TestWaitLeavesNoGoroutine(t *testing.T) {
	m := New[int](Options{Logger: quiet()})
	release := make(chan struct{})
	_, _ = m.Submit("x", 0, func(ctx context.Context, _ func(int)) (any, error) { <-release; return nil, nil })
	before := runtime.NumGoroutine()
	for i := 0; i < 50; i++ {
		m.Wait(time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Errorf("goroutines %d -> %d after 50 timed-out waits", before, after)
	}
	close(release)
	if !m.Wait(5 * time.Second) {
		t.Error("Wait after the job ended")
	}
	m.Stop()
}
