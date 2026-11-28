// Package tooltest holds test helpers for servers built on mcptool (design
// §6): a client opened over a pipe, the three probe clients of organization
// ADR-030 §7, a call helper, and the schema contract of ADR-021 §10. A
// server is served once (nlink-jp/mcp's Serve), so the helpers take a
// function that builds a fresh one.
package tooltest

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcp/probe"

	"github.com/nlink-jp/mcptool"
)

// NewServer builds a fresh server each call.
type NewServer func(t testing.TB) *mcptool.Server

const timeout = 10 * time.Second

// Open serves a new server over io.Pipe and returns a dual-era client opened
// on it. Cleanup ends the input and waits for the server to return.
func Open(t testing.TB, newServer NewServer) *client.Client {
	t.Helper()
	return OpenWith(t, newServer, client.Options{})
}

// OpenWith is Open with the client's options: CancelNotice, for a test of
// cancellation, makes a call whose ctx ends send notifications/cancelled.
func OpenWith(t testing.TB, newServer NewServer, opts client.Options) *client.Client {
	t.Helper()
	s := newServer(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = s.Serve(ctx, inR, outW)
		_ = outW.Close()
		close(done)
	}()
	kill := func() { cancel(); _ = inW.Close(); _ = inR.Close() }
	conn, err := client.NewLineConn(outR, inW, kill, client.LineOptions{})
	if err != nil {
		kill()
		t.Fatal(err)
	}
	octx, ocancel := context.WithTimeout(context.Background(), timeout)
	defer ocancel()
	c, err := client.Open(octx, conn, opts)
	if err != nil {
		kill()
		t.Fatalf("tooltest: open: %v", err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		_ = inW.Close() // end of input: the server answers what it has and returns
		select {
		case <-done:
		case <-time.After(timeout):
			kill()
			<-done
		}
		cancel()
	})
	return c
}

// Call calls the tool with raw JSON arguments and returns the result.
func Call(t testing.TB, c *client.Client, name, args string) *client.ToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r, err := c.CallTool(ctx, name, json.RawMessage(args), nil)
	if err != nil {
		t.Fatalf("tooltest: call %s: %v", name, err)
	}
	return r
}

// ToolError reads the structured error of an isError result with one text
// block.
func ToolError(r *client.ToolResult) (*mcptool.Error, bool) {
	if r == nil || !r.IsError || len(r.Content) != 1 {
		return nil, false
	}
	var b struct{ Type, Text string }
	if json.Unmarshal(r.Content[0], &b) != nil || b.Type != "text" {
		return nil, false
	}
	var e mcptool.Error
	if json.Unmarshal([]byte(b.Text), &e) != nil || e.Code == "" {
		return nil, false
	}
	return &e, true
}

// ProbeMatrix runs the three probe clients (legacy only, dual, modern only)
// each against a new server: each opens in the era a dual-era server should,
// with no violation and no warning.
func ProbeMatrix(t *testing.T, newServer NewServer) {
	t.Helper()
	for _, kind := range []probe.ClientKind{probe.ClientLegacyOnly, probe.ClientDual, probe.ClientModernOnly} {
		s := newServer(t)
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { _ = s.Serve(ctx, inR, outW); _ = outW.Close(); close(done) }()
		r := probe.Run(ctx, kind, outR, inW, probe.ClientOptions{StepTimeout: 5 * time.Second})
		_ = inW.Close()
		cancel()
		<-done
		if want := probe.Expect(kind, probe.ServerDual); r.Outcome != want || len(r.Violations) != 0 || len(r.Warnings) != 0 {
			t.Errorf("tooltest: %v probe: outcome %s (want %s), violations %v, warnings %v, error %s",
				kind, r.Outcome, want, r.Violations, r.Warnings, r.Error)
		}
	}
}

// Contract is what SchemaContract checks beyond registration (design §6).
type Contract struct {
	PathTools []string // tools that return a path: work_dir must be required
	Retired   []string // spellings no schema or description may hold; nil means the ADR-021 ones
}

var retiredWorkDir = []string{"workspace_root", "workspaceRoot", "workspace_dir"}

// SchemaContract checks the schema contract of ADR-021 §10 that
// registration does not: every path tool requires work_dir, and no schema or
// description holds a retired spelling. (Closed schemas are checked when a
// tool is registered.)
func SchemaContract(t testing.TB, s *mcptool.Server, c Contract) {
	t.Helper()
	retired := c.Retired
	if retired == nil {
		retired = retiredWorkDir
	}
	tools := map[string]mcptool.Tool{}
	for _, tool := range s.Tools() {
		tools[tool.Name] = tool
		text := tool.Description + " " + string(tool.InputSchema)
		for _, r := range retired {
			if strings.Contains(text, r) {
				t.Errorf("tooltest: tool %s holds the retired spelling %q", tool.Name, r)
			}
		}
	}
	for _, name := range c.PathTools {
		tool, ok := tools[name]
		if !ok {
			t.Errorf("tooltest: path tool %s is not registered", name)
			continue
		}
		var sch struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		_ = json.Unmarshal(tool.InputSchema, &sch)
		_, declared := sch.Properties["work_dir"]
		required := false
		for _, r := range sch.Required {
			required = required || r == "work_dir"
		}
		if !declared || !required {
			t.Errorf("tooltest: path tool %s does not require work_dir", name)
		}
	}
}
