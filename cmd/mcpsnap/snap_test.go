package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
	"github.com/nlink-jp/mcptool/tooltest"
)

type echoArgs struct {
	Text  string  `json:"text"`
	N     float64 `json:"n,omitempty"`
	Loose any     `json:"loose,omitempty"`
}

const echoSchema = `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string"},"n":{"type":["number","null"]},"loose":{}}}`

func echoServer(t testing.TB) *mcptool.Server {
	s, err := mcptool.New(mcptool.Info{Name: "snap", Version: "1", Instructions: "Echo."}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.Add(s, mcptool.Tool{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(echoSchema)},
		func(ctx context.Context, a echoArgs) (any, error) { return a, nil }); err != nil {
		t.Fatal(err)
	}
	return s
}

// A stand-in whose argument errors carry another code, as a copy that had not
// moved would.
func standIn(t testing.TB) *mcptool.Server {
	s, err := mcptool.New(mcptool.Info{Name: "snap", Version: "0", Instructions: "Echo."}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.AddRaw(s, mcptool.Tool{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(echoSchema)},
		func(ctx context.Context, a json.RawMessage) (any, error) {
			return nil, mcptool.NewError("invalid_input", "arguments: bad")
		}); err != nil {
		t.Fatal(err)
	}
	return s
}

func snapshot(t *testing.T, newServer tooltest.NewServer) *Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := record(ctx, tooltest.Open(t, newServer), []string{"echo"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProbes(t *testing.T) {
	var names []string
	for _, p := range probes(readSchema(json.RawMessage(echoSchema))) {
		names = append(names, p.name)
		if p.name == "wrong type for n" && (p.args["n"] != "mcpsnap" || p.args["text"] != "mcpsnap") {
			t.Errorf("wrong type for n: %v (the required text gets a placeholder)", p.args)
		}
		if p.name == "wrong type for text" && p.args["text"] != 0 {
			t.Errorf("wrong type for text: %v", p.args)
		}
	}
	// loose declares no type: no wrong-type call for it.
	if got := strings.Join(names, ", "); got != "unknown argument, wrong type for n, wrong type for text, no arguments" {
		t.Errorf("probes: %s", got)
	}
}

func TestSameServerNoDifference(t *testing.T) {
	a, b := snapshot(t, echoServer), snapshot(t, echoServer)
	if d := diff(a, b); len(d) != 0 {
		t.Errorf("differences: %v", d)
	}
	if len(a.Calls) != 4 || a.Calls[0].Code != mcptool.CodeInvalidArguments || a.Calls[3].Code != mcptool.CodeMissingArgument {
		t.Errorf("calls %+v", a.Calls)
	}
}

func TestAChangedCodeIsADifference(t *testing.T) {
	d := diff(snapshot(t, standIn), snapshot(t, echoServer))
	joined := strings.Join(d, "\n")
	if !strings.Contains(joined, "call echo / unknown argument: invalid_input -> invalid_arguments") ||
		!strings.Contains(joined, "call echo / no arguments: invalid_input -> missing_argument") {
		t.Errorf("diff:\n%s", joined)
	}
	if strings.Contains(joined, "instructions") || strings.Contains(joined, "tool echo") {
		t.Errorf("only the calls differ:\n%s", joined)
	}
}

// The command end to end: the test binary itself serves as the MCP server.
func TestCommand(t *testing.T) {
	if os.Getenv("MCPSNAP_CHILD") == "1" {
		_ = serve.Run(context.Background(), echoServer(t), serve.Options{})
		os.Exit(0)
	}
	dir := t.TempDir()
	rec := func(name string) string {
		var out, errb bytes.Buffer
		t.Setenv("MCPSNAP_CHILD", "1")
		code := run([]string{"record", "-call", "echo", "--", os.Args[0], "-test.run=^TestCommand$"}, &out, &errb)
		if code != 0 {
			t.Fatalf("record: %d %s", code, errb.String())
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := rec("a.json"), rec("b.json")
	var out, errb bytes.Buffer
	if code := run([]string{"diff", a, b}, &out, &errb); code != 0 {
		t.Errorf("diff exit %d: %s %s", code, out.String(), errb.String())
	}
	if code := run([]string{"record", "-call", "nosuch", "--", os.Args[0], "-test.run=^TestCommand$"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "no such tool") {
		t.Errorf("unknown -call: %d %s", code, errb.String())
	}
}
