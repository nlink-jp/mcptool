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

	"github.com/nlink-jp/mcp/client"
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
	s, err := record(ctx, tooltest.Open(t, newServer), []string{"echo"}, allProbes)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProbes(t *testing.T) {
	var names []string
	for _, p := range probes(readSchema(json.RawMessage(echoSchema)), allProbes) {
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

// Migration policy §5, §8: the default sends an unknown name and a wrong
// type; no arguments only when named.
func TestDefaultProbesLeaveOutNoArguments(t *testing.T) {
	sel, err := parseProbes("")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range probes(readSchema(json.RawMessage(echoSchema)), sel) {
		names = append(names, p.name)
	}
	if got := strings.Join(names, ", "); got != "unknown argument, wrong type for n, wrong type for text" {
		t.Errorf("default probes: %s", got)
	}
	if _, err := parseProbes("unknown,bogus"); err == nil {
		t.Error("an unknown probe name was accepted")
	}
	sel, _ = parseProbes("empty")
	if ps := probes(readSchema(json.RawMessage(echoSchema)), sel); len(ps) != 1 || ps[0].name != "no arguments" {
		t.Errorf("-probes empty: %v", ps)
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

// -probes is wired: an unknown kind stops the command before it starts anything.
func TestProbesFlag(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"record", "-probes", "bogus", "--", "never-run"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "unknown probe") {
		t.Errorf("exit %d: %s", code, errb.String())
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

// Pre-release pass: with "type": ["string","integer"], 0 is valid and a tool
// whose Go side is wider (any) would really run. The wrong value matches none
// of the declared types; when none is left, no call is sent.
func TestWrongValuesMatchNoDeclaredType(t *testing.T) {
	s := readSchema(json.RawMessage(`{"type":"object","properties":{
		"si":{"type":["string","integer"]},
		"all":{"type":["string","number","boolean","array","object","null"]}}}`))
	var si *probeCall
	ps := probes(s, allProbes)
	for i := range ps {
		if ps[i].name == "wrong type for all" {
			t.Errorf("a call was made for an argument every type is declared for: %v", ps[i].args)
		}
		if ps[i].name == "wrong type for si" {
			si = &ps[i]
		}
	}
	if si == nil {
		t.Fatal("no wrong-type call for si")
	}
	switch si.args["si"].(type) {
	case string, int, float64:
		t.Errorf("si got %v, a declared type", si.args["si"])
	}
}

// Large integers in a schema keep their digits.
func TestCanonicalKeepsLargeIntegers(t *testing.T) {
	if got := string(canonical(json.RawMessage(`{"maximum": 12345678901234567890}`))); got != `{"maximum":12345678901234567890}` {
		t.Errorf("got %s", got)
	}
}

// null is not wrong for an optional argument (mcptool reads it as absent), so
// it is never chosen (second pre-release pass).
func TestNullIsNeverTheWrongValue(t *testing.T) {
	s := readSchema(json.RawMessage(`{"type":"object","properties":{"opt":{"type":["string","integer","boolean","array","object"]}}}`))
	for _, p := range probes(s, allProbes) {
		if p.name == "wrong type for opt" {
			t.Errorf("sent %v", p.args)
		}
	}
}

// canonical keeps the bytes of a value followed by more data.
func TestCanonicalRefusesTrailingData(t *testing.T) {
	if got := string(canonical(json.RawMessage(`{"a":1} {"b":2}`))); got != `{"a":1} {"b":2}` {
		t.Errorf("got %s", got)
	}
}

// Annotations are recorded with sorted keys, and losing or changing them is a
// difference: a migration that dropped them would otherwise pass unseen.
func TestAnnotationsAreRecordedAndCompared(t *testing.T) {
	withAnn := func(ann string) tooltest.NewServer {
		return func(t testing.TB) *mcptool.Server {
			s, err := mcptool.New(mcptool.Info{Name: "snap", Version: "1", Instructions: "Echo."}, mcptool.Options{})
			if err != nil {
				t.Fatal(err)
			}
			tool := mcptool.Tool{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(echoSchema)}
			if ann != "" {
				tool.Annotations = json.RawMessage(ann)
			}
			if err := mcptool.Add(s, tool, func(ctx context.Context, a echoArgs) (any, error) { return a, nil }); err != nil {
				t.Fatal(err)
			}
			return s
		}
	}
	ann := snapshot(t, withAnn(`{"readOnlyHint":true,"openWorldHint":true}`))
	if got := string(ann.Tools[0].Annotations); got != `{"openWorldHint":true,"readOnlyHint":true}` {
		t.Errorf("recorded annotations %s", got)
	}
	if d := diff(ann, snapshot(t, withAnn(`{"openWorldHint":true,"readOnlyHint":true}`))); len(d) != 0 {
		t.Errorf("the same annotations in another key order differ: %v", d)
	}
	lost := strings.Join(diff(ann, snapshot(t, echoServer)), "\n")
	if !strings.Contains(lost, `tool echo: annotations {"openWorldHint":true,"readOnlyHint":true} -> (none)`) {
		t.Errorf("lost annotations: %s", lost)
	}
	changed := strings.Join(diff(ann, snapshot(t, withAnn(`{"readOnlyHint":false,"openWorldHint":true}`))), "\n")
	if !strings.Contains(changed, `tool echo: annotations {"openWorldHint":true,"readOnlyHint":true} -> {"openWorldHint":true,"readOnlyHint":false}`) {
		t.Errorf("changed annotations: %s", changed)
	}
	if b, _ := json.Marshal(snapshot(t, echoServer).Tools[0]); strings.Contains(string(b), "annotations") || strings.Contains(string(b), "title") {
		t.Errorf("a tool without annotations or a title records them: %s", b)
	}
}

// Every field of an entry is taken from what the server sent — title and
// outputSchema too, which no mcptool server sends — and each is compared,
// in both directions.
func TestEveryFieldOfAnEntryIsRecordedAndCompared(t *testing.T) {
	raw := `{"name":"t","title":"T","description":"d","inputSchema":{"type":"object","b":1,"a":2},` +
		`"outputSchema":{"type":"object","z":1,"y":2},"annotations":{"readOnlyHint":true}}`
	got := toolSnap(client.Tool{Name: "t", Title: "T", Description: "d", InputSchema: json.RawMessage(`{"type":"object","b":1,"a":2}`), Raw: json.RawMessage(raw)})
	if got.Title != "T" || string(got.InputSchema) != `{"a":2,"b":1,"type":"object"}` ||
		string(got.OutputSchema) != `{"type":"object","y":2,"z":1}` || string(got.Annotations) != `{"readOnlyHint":true}` {
		t.Errorf("toolSnap = %+v", got)
	}
	bare := toolSnap(client.Tool{Name: "t", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), Raw: json.RawMessage(`{"name":"t","description":"d","inputSchema":{"type":"object"}}`)})
	if bare.Title != "" || bare.OutputSchema != nil || bare.Annotations != nil {
		t.Errorf("absent fields were recorded: %+v", bare)
	}
	full := &Snapshot{Tools: []ToolSnap{got}, Calls: []CallSnap{}}
	none := &Snapshot{Tools: []ToolSnap{{Name: "t", Description: "d", InputSchema: got.InputSchema}}, Calls: []CallSnap{}}
	added := strings.Join(diff(none, full), "\n")
	for _, want := range []string{
		`tool t: title "" -> "T"`,
		`tool t: outputSchema (none) -> {"type":"object","y":2,"z":1}`,
		`tool t: annotations (none) -> {"readOnlyHint":true}`,
	} {
		if !strings.Contains(added, want) {
			t.Errorf("added: missing %q in\n%s", want, added)
		}
	}
	removed := strings.Join(diff(full, none), "\n")
	if !strings.Contains(removed, `tool t: outputSchema {"type":"object","y":2,"z":1} -> (none)`) || !strings.Contains(removed, `tool t: title "T" -> ""`) {
		t.Errorf("removed:\n%s", removed)
	}
}
