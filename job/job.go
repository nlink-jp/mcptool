// Package job is the check_job job manager (design §5; organization ADR-030
// §4): long work submitted by a tool and polled by another. Each repository
// chooses its progress type P and builds its check_job JSON from a Snapshot.
package job

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// State is a job's state.
type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// Options configure a Manager. The zero value runs one job at a time.
type Options struct {
	Runners      int          // how many run at once; default 1
	Unbounded    bool         // no queue: a submitted job runs at once (Runners unused)
	MaxLive      int          // queued plus running; default 128; beyond it ErrTooMany
	KeepFinished int          // finished jobs kept; default 32; the earliest finished go first
	Logger       *slog.Logger // where a panic's stack goes; nil: Warn and above to stderr
}

const (
	defaultMaxLive      = 128
	defaultKeepFinished = 32
	maxPanicBytes       = 128
)

// Work is the job's work. A Work that sees its context cancelled returns an
// error (ctx.Err() or one wrapping it). report may be called concurrently; a
// P passed to it is not changed afterwards.
type Work[P any] func(ctx context.Context, report func(P)) (any, error)

// Snapshot is a copy of one job's record.
type Snapshot[P any] struct {
	ID, Label                       string
	State                           State
	Progress                        P
	Result                          any
	Err                             error // when failed; the reason when cancelled
	CancelledBeforeStart            bool
	QueuedAt, StartedAt, FinishedAt time.Time
}

var (
	ErrTooMany = errors.New("job: too many jobs are queued or running")
	ErrStopped = errors.New("job: the server is shutting down")
)

type record[P any] struct {
	snap Snapshot[P]
	work Work[P]
}

// Manager runs and remembers jobs.
type Manager[P any] struct {
	opts   Options
	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	work     *sync.Cond    // a job was queued, or the manager stopped
	idle     chan struct{} // closed while no job is queued or running
	jobs     map[string]*record[P]
	queue    []*record[P]
	finished []string // ids, in the order they finished
	live     int      // queued plus running
	stopped  bool

	// afterDequeue runs between taking a job from the queue and checking
	// the context; tests set it before submitting, to cancel at that point
	// (design §5).
	afterDequeue func()
}

// New starts a manager.
func New[P any](o Options) *Manager[P] {
	if o.Runners <= 0 {
		o.Runners = 1
	}
	if o.MaxLive <= 0 {
		o.MaxLive = defaultMaxLive
	}
	if o.KeepFinished <= 0 {
		o.KeepFinished = defaultKeepFinished
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager[P]{opts: o, log: log, ctx: ctx, cancel: cancel, jobs: map[string]*record[P]{}}
	m.work = sync.NewCond(&m.mu)
	m.idle = make(chan struct{})
	close(m.idle) // nothing is queued or running yet
	if !o.Unbounded {
		for i := 0; i < o.Runners; i++ {
			go m.runner()
		}
	}
	return m
}

// Submit queues a job (or, Unbounded, starts it) and returns its id. It never
// waits: beyond MaxLive it returns ErrTooMany, after Stop ErrStopped.
func (m *Manager[P]) Submit(label string, initial P, w Work[P]) (string, error) {
	id, err := newID()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return "", ErrStopped
	}
	if m.live >= m.opts.MaxLive {
		return "", ErrTooMany
	}
	rec := &record[P]{snap: Snapshot[P]{ID: id, Label: label, State: Queued, Progress: initial, QueuedAt: time.Now()}, work: w}
	m.jobs[id] = rec
	if m.live == 0 {
		m.idle = make(chan struct{})
	}
	m.live++
	if m.opts.Unbounded {
		go m.start(rec)
	} else {
		m.queue = append(m.queue, rec)
		m.work.Signal()
	}
	return id, nil
}

// Get returns a copy of the job's record, with the last progress reported.
func (m *Manager[P]) Get(id string) (Snapshot[P], bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.jobs[id]
	if !ok {
		return Snapshot[P]{}, false
	}
	return rec.snap, true
}

// Stop cancels the running jobs, settles every queued job as cancelled
// before it started, and makes every later Submit return ErrStopped. It may
// be called more than once.
func (m *Manager[P]) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	m.stopped = true
	m.cancel()
	for _, rec := range m.queue {
		m.cancelBeforeStartLocked(rec)
	}
	m.queue = nil
	m.work.Broadcast()
}

// Wait waits until no job is queued or running, and reports whether that
// happened within timeout.
func (m *Manager[P]) Wait(timeout time.Duration) bool {
	m.mu.Lock()
	idle := m.idle
	m.mu.Unlock()
	select {
	case <-idle: // idle already: true even for a zero timeout
		return true
	default:
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-idle:
		return true
	case <-timer.C:
		return false
	}
}

func (m *Manager[P]) runner() {
	for {
		m.mu.Lock()
		for len(m.queue) == 0 && !m.stopped {
			m.work.Wait()
		}
		if len(m.queue) == 0 { // stopped, and Stop settled the queue
			m.mu.Unlock()
			return
		}
		rec := m.queue[0]
		m.queue = m.queue[1:]
		m.mu.Unlock()
		m.start(rec)
	}
}

// start checks the context right after the job was taken, then runs it.
func (m *Manager[P]) start(rec *record[P]) {
	if m.afterDequeue != nil {
		m.afterDequeue()
	}
	m.mu.Lock()
	if m.ctx.Err() != nil {
		m.cancelBeforeStartLocked(rec)
		m.mu.Unlock()
		return
	}
	rec.snap.State = Running
	rec.snap.StartedAt = time.Now()
	m.mu.Unlock()
	result, err := m.run(rec)
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case err == nil:
		rec.snap.State = Done
		rec.snap.Result = result
	case m.ctx.Err() != nil:
		rec.snap.State = Cancelled
		rec.snap.Err = fmt.Errorf("the server shut down while it ran: %w", context.Canceled)
	default:
		rec.snap.State = Failed
		rec.snap.Err = err
	}
	m.finishLocked(rec)
}

// run runs the work, recording a panic as the job's failure.
func (m *Manager[P]) run(rec *record[P]) (result any, err error) {
	defer func() {
		if v := recover(); v != nil {
			m.log.Warn("job: the work panicked", "job", rec.snap.ID, "label", rec.snap.Label, "stack", string(debug.Stack()))
			result, err = nil, fmt.Errorf("panic: %s", clip(fmt.Sprint(v), maxPanicBytes))
		}
	}()
	report := func(p P) {
		m.mu.Lock()
		rec.snap.Progress = p
		m.mu.Unlock()
	}
	return rec.work(m.ctx, report)
}

func (m *Manager[P]) cancelBeforeStartLocked(rec *record[P]) {
	rec.snap.State = Cancelled
	rec.snap.CancelledBeforeStart = true
	rec.snap.Err = fmt.Errorf("the server shut down before the job started: %w", context.Canceled)
	m.finishLocked(rec)
}

func (m *Manager[P]) finishLocked(rec *record[P]) {
	rec.snap.FinishedAt = time.Now()
	m.live--
	m.finished = append(m.finished, rec.snap.ID)
	for len(m.finished) > m.opts.KeepFinished {
		delete(m.jobs, m.finished[0])
		m.finished = m.finished[1:]
	}
	if m.live == 0 {
		close(m.idle)
	}
}

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "job_" + hex.EncodeToString(b[:]), nil
}

// clip is at most max bytes, never cut inside a character, control
// characters replaced by '?' (design §1).
func clip(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r == utf8.RuneError || r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			r = '?'
		}
		if b.Len()+utf8.RuneLen(r) > max {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
