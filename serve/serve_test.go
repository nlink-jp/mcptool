package serve_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
)

func newServer(t *testing.T) *mcptool.Server {
	t.Helper()
	s, err := mcptool.New(mcptool.Info{Name: "t", Version: "0"}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "ping", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(ctx context.Context) (any, error) { return "pong", nil }); err != nil {
		t.Fatal(err)
	}
	return s
}

type fakeBackground struct {
	name  string
	log   *[]string
	mu    *sync.Mutex
	stops bool
}

func (f *fakeBackground) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	*f.log = append(*f.log, "stop "+f.name)
}

func (f *fakeBackground) Wait(d time.Duration) bool {
	f.mu.Lock()
	*f.log = append(*f.log, "wait "+f.name)
	f.mu.Unlock()
	if !f.stops {
		time.Sleep(d)
		return false
	}
	return true
}

// Design §4: Run asks for SIGINT and SIGTERM, then after Serve stops every
// background, waits for each, and reports whether all stopped.
func TestRunOrderAndSignals(t *testing.T) {
	var asked []os.Signal
	orig := serve.NotifyContext
	t.Cleanup(func() { serve.NotifyContext = orig })
	var mu sync.Mutex
	var log []string
	serve.NotifyContext = func(ctx context.Context, sig ...os.Signal) (context.Context, context.CancelFunc) {
		asked = sig
		c, cancel := context.WithCancel(ctx)
		return c, func() {
			mu.Lock()
			log = append(log, "signals released")
			mu.Unlock()
			cancel()
		}
	}
	a := &fakeBackground{name: "a", log: &log, mu: &mu, stops: true}
	b := &fakeBackground{name: "b", log: &log, mu: &mu, stops: true}
	drained := "not called"
	var out bytes.Buffer
	err := serve.Run(context.Background(), newServer(t), serve.Options{
		Stdin:      strings.NewReader(""), // EOF at once
		Stdout:     &out,
		Background: []serve.Background{a, b},
		AfterDrain: func(ok bool) {
			mu.Lock()
			defer mu.Unlock()
			if ok {
				drained = "drained"
			} else {
				drained = "not drained"
			}
			log = append(log, "after")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || asked[0] != os.Interrupt || asked[1] != syscall.SIGTERM {
		t.Errorf("signals %v", asked)
	}
	// The signals are released as soon as Serve returns, so a second
	// Ctrl+C during the drain ends the process as it normally would.
	if got := strings.Join(log, ","); !strings.HasPrefix(got, "signals released,stop a,stop b,wait a,wait b,after") || drained != "drained" {
		t.Errorf("order %q, %s", got, drained)
	}
}

// A background that does not stop within the timeout is reported, and
// AfterDrain hears false (image-forge leaves its engine to the process's end).
func TestRunReportsWorkThatDidNotStop(t *testing.T) {
	var mu sync.Mutex
	var log []string
	stuck := &fakeBackground{name: "stuck", log: &log, mu: &mu, stops: false}
	var logs bytes.Buffer
	drained := true
	start := time.Now()
	err := serve.Run(context.Background(), newServer(t), serve.Options{
		Stdin:        strings.NewReader(""),
		Stdout:       io.Discard,
		Background:   []serve.Background{stuck},
		DrainTimeout: 100 * time.Millisecond,
		AfterDrain:   func(ok bool) { drained = ok },
		Logger:       slog.New(slog.NewTextHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if drained || !strings.Contains(logs.String(), "did not stop") {
		t.Errorf("drained %v, logs %q", drained, logs.String())
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Run took %v past a 100ms drain timeout", took)
	}
}

// A cancelled ctx (what a signal does) ends Serve while it waits for input.
func TestRunEndsOnCancel(t *testing.T) {
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve.Run(ctx, newServer(t), serve.Options{Stdin: inR, Stdout: io.Discard})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
}
