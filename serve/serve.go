// Package serve runs an mcptool.Server over stdio: signals, and the phase
// after Serve returns that stops background work, waits for it within a
// bound, and frees resources only when it stopped (design §4).
package serve

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nlink-jp/mcptool"
)

// Background is work that outlives a call: a job manager, say.
type Background interface {
	Stop()                           // cancel; may be called more than once
	Wait(timeout time.Duration) bool // wait until stopped; true if in time
}

// Options configure Run. The zero value serves os.Stdin and os.Stdout.
type Options struct {
	Stdin        io.Reader // nil: os.Stdin
	Stdout       io.Writer // nil: os.Stdout; pass what GuardStdout returned
	Background   []Background
	DrainTimeout time.Duration      // default 30s, for all of them together
	AfterDrain   func(drained bool) // called once after the wait (close an engine, say)
	Logger       *slog.Logger       // nil: Warn and above to stderr
}

const defaultDrainTimeout = 30 * time.Second

// NotifyContext is the seam tests replace to see which signals Run asks for.
var NotifyContext = signal.NotifyContext

// Run serves s until stdin ends, a signal arrives or a write fails, then
// stops the background work in order, waits for it within DrainTimeout, and
// calls AfterDrain with whether it all stopped. It returns Serve's result.
func Run(ctx context.Context, s *mcptool.Server, o Options) error {
	in, out := o.Stdin, o.Stdout
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	sctx, stop := NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	err := s.Serve(sctx, in, out)
	// Release the signals at once: a second Ctrl+C during the drain ends the
	// process as it normally would.
	stop()

	for _, b := range o.Background {
		b.Stop()
	}
	timeout := o.DrainTimeout
	if timeout <= 0 {
		timeout = defaultDrainTimeout
	}
	deadline := time.Now().Add(timeout)
	drained := true
	for i, b := range o.Background {
		left := time.Until(deadline)
		if left < 0 {
			left = 0
		}
		if !b.Wait(left) {
			drained = false
			log.Warn("serve: background work did not stop within the drain timeout; resources are left to the end of the process", "background", i, "timeout", timeout)
		}
	}
	if o.AfterDrain != nil {
		o.AfterDrain(drained)
	}
	return err
}
