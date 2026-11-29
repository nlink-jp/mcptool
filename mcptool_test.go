package mcptool_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcptool"
)

// open serves s over a pipe and returns a client opened on it (the tooltest
// package does the same for other repositories).
func open(t *testing.T, s *mcptool.Server) *client.Client {
	t.Helper()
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
		t.Fatal(err)
	}
	octx, ocancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer ocancel()
	c, err := client.Open(octx, conn, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		_ = inW.Close() // end of input: the server answers what it has and returns
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			kill()
			<-done
		}
		cancel()
	})
	return c
}

func call(t *testing.T, c *client.Client, name, args string) *client.ToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := c.CallTool(ctx, name, json.RawMessage(args), nil)
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return r
}

func text(t *testing.T, r *client.ToolResult) string {
	t.Helper()
	if len(r.Content) != 1 {
		t.Fatalf("want one block, got %d", len(r.Content))
	}
	var b struct{ Type, Text string }
	if err := json.Unmarshal(r.Content[0], &b); err != nil || b.Type != "text" {
		t.Fatalf("block %s", r.Content[0])
	}
	return b.Text
}

func toolError(t *testing.T, r *client.ToolResult) mcptool.Error {
	t.Helper()
	if !r.IsError {
		t.Fatalf("not an error: %s", text(t, r))
	}
	var e mcptool.Error
	if err := json.Unmarshal([]byte(text(t, r)), &e); err != nil {
		t.Fatalf("error JSON %q: %v", text(t, r), err)
	}
	return e
}

func newServer(t *testing.T) *mcptool.Server {
	t.Helper()
	s, err := mcptool.New(mcptool.Info{Name: "t", Version: "0"}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type item struct {
	Label string `json:"label"`
	Count int    `json:"count,omitempty"`
}

type echoArgs struct {
	Text   string            `json:"text"`
	N      float64           `json:"n,omitempty"`
	Items  []item            `json:"items,omitempty"`
	ByName map[string]item   `json:"by_name,omitempty"`
	Raw    json.RawMessage   `json:"raw,omitempty"`
	Any    any               `json:"any,omitempty"`
	When   *time.Time        `json:"when,omitempty"`
	Tags   map[string]string `json:"tags,omitempty"`
}

const echoSchema = `{"type":"object","additionalProperties":false,"required":["text"],"properties":{
	"text":{"type":"string"},"n":{"type":"number"},"items":{"type":"array"},"by_name":{"type":"object"},
	"raw":{},"any":{},"when":{"type":"string"},"tags":{"type":"object"}}}`

func echoServer(t *testing.T) *client.Client {
	s := newServer(t)
	if err := mcptool.Add(s, mcptool.Tool{Name: "echo", InputSchema: json.RawMessage(echoSchema)},
		func(ctx context.Context, a echoArgs) (any, error) { return a, nil }); err != nil {
		t.Fatal(err)
	}
	return open(t, s)
}

// Design §9, row 1: a name in another case passes in the copies. Here it is
// unknown, at the top and nested (array elements, map values), and nothing
// is matched inside json.RawMessage, any or an Unmarshaler.
func TestNamesMatchByteForByte(t *testing.T) {
	c := echoServer(t)
	cases := []struct{ args, argument, has string }{
		{`{"Text":"x"}`, "Text", `unknown argument "Text"`},
		{`{"text":"x","items":[{"label":"a"},{"Label":"b"}]}`, "items", `unknown field "1.Label"`},
		{`{"text":"x","by_name":{"k":{"Count":1}}}`, "by_name", `unknown field "*.Count"`},
		{`{"text":"x","items":[{"label":"a","extra":1}]}`, "items", `unknown field "0.extra"`},
	}
	for _, tc := range cases {
		e := toolError(t, call(t, c, "echo", tc.args))
		if e.Code != mcptool.CodeInvalidArguments || e.Details["argument"] != tc.argument || !strings.Contains(e.Message, tc.has) {
			t.Errorf("%s: %+v", tc.args, e)
		}
	}
	ok := call(t, c, "echo", `{"text":"x","raw":{"AnyCase":1},"any":{"Free":1},"tags":{"Free":"y"},"when":"2026-11-28T00:00:00Z"}`)
	if ok.IsError {
		t.Fatalf("free names refused: %s", text(t, ok))
	}
}

// Design §9, row 3: no Go type names; the expected type comes from the schema.
func TestTypeErrorsSayTheSchemaType(t *testing.T) {
	c := echoServer(t)
	e := toolError(t, call(t, c, "echo", `{"text":"x","n":"many"}`))
	if e.Code != mcptool.CodeInvalidArguments || e.Details["argument"] != "n" || e.Message != `argument "n" must be a number` {
		t.Errorf("%+v", e)
	}
	e = toolError(t, call(t, c, "echo", `{"text":"x","items":[{"label":"a","count":"x"}]}`))
	if !strings.Contains(e.Message, "must be an integer") || e.Details["argument"] != "items" {
		t.Errorf("nested: %+v", e)
	}
	for _, bad := range []string{"Go struct", "mcptool", "echoArgs", "float64", "item"} {
		if strings.Contains(e.Message, bad) && bad != "item" || strings.Contains(e.Message, "mcptool_test") {
			t.Errorf("message names %q: %s", bad, e.Message)
		}
	}
}

func TestMissingRequired(t *testing.T) {
	c := echoServer(t)
	for _, args := range []string{`{}`, `{"text":null}`} {
		e := toolError(t, call(t, c, "echo", args))
		if e.Code != mcptool.CodeMissingArgument || e.Details["argument"] != "text" || e.Message != `missing required argument "text"` {
			t.Errorf("%s: %+v", args, e)
		}
	}
}

// Design §2.3: unknown names first, then missing, then types.
func TestTheFirstProblemFound(t *testing.T) {
	c := echoServer(t)
	if e := toolError(t, call(t, c, "echo", `{"zz":1,"n":"x"}`)); e.Code != mcptool.CodeInvalidArguments || e.Details["argument"] != "zz" {
		t.Errorf("unknown first: %+v", e)
	}
	if e := toolError(t, call(t, c, "echo", `{"n":"x"}`)); e.Code != mcptool.CodeMissingArgument {
		t.Errorf("missing before type: %+v", e)
	}
	if e := toolError(t, call(t, c, "echo", `{"b":1,"a":2}`)); e.Details["argument"] != "a" {
		t.Errorf("lexical order: %+v", e)
	}
}

func TestDecodedArgumentsReachTheHandler(t *testing.T) {
	c := echoServer(t)
	got := text(t, call(t, c, "echo", `{"text":"<b>&</b>","n":1.5,"items":[{"label":"a","count":2}],"by_name":{"k":{"label":"z"}}}`))
	want := `{"text":"<b>&</b>","n":1.5,"items":[{"label":"a","count":2}],"by_name":{"k":{"label":"z"}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Design §9, row 2: a handler that reads no arguments refuses unknown names.
func TestNoArgsRefusesAnyName(t *testing.T) {
	s := newServer(t)
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "usage", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(ctx context.Context) (any, error) { return mcptool.Text("# manual"), nil }); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	if e := toolError(t, call(t, c, "usage", `{"x":1}`)); e.Code != mcptool.CodeInvalidArguments || e.Details["argument"] != "x" {
		t.Errorf("%+v", e)
	}
	if got := text(t, call(t, c, "usage", `{}`)); got != "# manual" {
		t.Errorf("manual %q", got)
	}
}

type base struct {
	Owner string `json:"owner"`
}
type withEmbedded struct {
	base
	Name string `json:"name"`
}

// Design §9, row 4: the asn, cert and vpn copies dropped embedded fields.
func TestEmbeddedFieldsArePromoted(t *testing.T) {
	s := newServer(t)
	if err := mcptool.Add(s, mcptool.Tool{Name: "e", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"owner":{"type":"string"},"name":{"type":"string"}}}`)},
		func(ctx context.Context, a withEmbedded) (any, error) { return a.Owner + "/" + a.Name, nil }); err != nil {
		t.Fatal(err)
	}
	if got := text(t, call(t, open(t, s), "e", `{"owner":"o","name":"n"}`)); got != `"o/n"` {
		t.Errorf("got %s", got)
	}
}

// Design §9, row 5 and §2.2: registration refuses what would ship wrong.
func TestRegistrationRefuses(t *testing.T) {
	type one struct {
		A string `json:"a"`
	}
	type untagged struct {
		A string
	}
	type dupInner struct {
		A string `json:"a"`
	}
	type dup struct {
		dupInner
		B string `json:"a"`
	}
	type nestedUntagged struct {
		L []untagged `json:"l"`
	}
	closed := func(props string) json.RawMessage {
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + props + `}}`)
	}
	h := func(ctx context.Context, a one) (any, error) { return nil, nil }
	cases := []struct {
		name string
		err  func(s *mcptool.Server) error
	}{
		{"not closed", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"}}}`)}, h)
		}},
		{"not an object", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`[]`)}, h)
		}},
		{"type not object", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"string","additionalProperties":false}`)}, h)
		}},
		{"required not a property", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["b"],"properties":{"a":{}}}`)}, h)
		}},
		{"property without a field", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(`"a":{},"b":{}`)}, h)
		}},
		{"field without a property", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(``)}, h)
		}},
		{"field without a json name", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(`"A":{}`)}, func(ctx context.Context, a untagged) (any, error) { return nil, nil })
		}},
		{"two fields with one name", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(`"a":{}`)}, func(ctx context.Context, a dup) (any, error) { return nil, nil })
		}},
		{"nested field without a json name", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(`"l":{}`)}, func(ctx context.Context, a nestedUntagged) (any, error) { return nil, nil })
		}},
		{"not a struct", func(s *mcptool.Server) error {
			return mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: closed(``)}, func(ctx context.Context, a string) (any, error) { return nil, nil })
		}},
		{"no-args tool with properties", func(s *mcptool.Server) error {
			return mcptool.AddNoArgs(s, mcptool.Tool{Name: "x", InputSchema: closed(`"a":{}`)}, func(ctx context.Context) (any, error) { return nil, nil })
		}},
		{"raw tool not closed", func(s *mcptool.Server) error {
			return mcptool.AddRaw(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(ctx context.Context, a json.RawMessage) (any, error) { return nil, nil })
		}},
	}
	for _, tc := range cases {
		s := newServer(t)
		if err := tc.err(s); err == nil {
			t.Errorf("%s: registered", tc.name)
		}
		if len(s.Tools()) != 0 {
			t.Errorf("%s: a tool was added", tc.name)
		}
	}
}

type node struct {
	Name     string `json:"name"`
	Children []node `json:"children,omitempty"`
}

// A type that contains itself registers (the walk remembers types) and its
// names are matched at every depth.
func TestRecursiveTypes(t *testing.T) {
	s := newServer(t)
	if err := mcptool.Add(s, mcptool.Tool{Name: "tree", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"root":{"type":"object"}}}`)},
		func(ctx context.Context, a struct {
			Root node `json:"root"`
		}) (any, error) {
			return a.Root.Children[0].Name, nil
		}); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	if got := text(t, call(t, c, "tree", `{"root":{"name":"r","children":[{"name":"c"}]}}`)); got != `"c"` {
		t.Errorf("got %s", got)
	}
	if e := toolError(t, call(t, c, "tree", `{"root":{"name":"r","children":[{"Name":"c"}]}}`)); !strings.Contains(e.Message, `"children.0.Name"`) {
		t.Errorf("%+v", e)
	}
}

// Design §9, rows 6 and 7, and §2.4: errors.
func TestErrors(t *testing.T) {
	s := newServer(t)
	type none struct{}
	sch := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	add := func(name string, h func() (any, error)) {
		if err := mcptool.Add(s, mcptool.Tool{Name: name, InputSchema: sch}, func(ctx context.Context, a none) (any, error) { return h() }); err != nil {
			t.Fatal(err)
		}
	}
	add("plain", func() (any, error) { return nil, errors.New("disk on fire") })
	add("coded", func() (any, error) {
		return nil, fmt.Errorf("wrapped: %w", mcptool.NewError("quota", "no more").With("left", 0).AsRetryable())
	})
	add("bare", func() (any, error) { return nil, mcptool.NewError("x", "y") })
	add("chan", func() (any, error) { return make(chan int), nil })
	c := open(t, s)
	if e := toolError(t, call(t, c, "plain", `{}`)); e.Code != mcptool.CodeInternal || e.Message != "disk on fire" {
		t.Errorf("plain: %+v", e)
	}
	r := call(t, c, "coded", `{}`)
	if got := text(t, r); got != `{"code":"quota","message":"no more","details":{"left":0},"retryable":true}` {
		t.Errorf("coded: %s", got)
	}
	if got := text(t, call(t, c, "bare", `{}`)); got != `{"code":"x","message":"y"}` {
		t.Errorf("retryable false must be omitted: %s", got)
	}
	if e := toolError(t, call(t, c, "chan", `{}`)); e.Code != mcptool.CodeInternal || e.Message != "the result could not be encoded" {
		t.Errorf("chan: %+v", e)
	}
}

func TestErrorMethods(t *testing.T) {
	e := mcptool.NewError("a", "b")
	if e.Error() != "a: b" || mcptool.NewError("a", "").Error() != "a" {
		t.Error("Error()")
	}
	if !errors.Is(fmt.Errorf("w: %w", e), mcptool.NewError("a", "other")) || errors.Is(e, mcptool.NewError("z", "b")) {
		t.Error("Is")
	}
	w := e.With("k", 1)
	if e.Details != nil || w.Details["k"] != 1 {
		t.Error("With must copy")
	}
	d := w.WithDetails(map[string]any{"j": 2})
	if _, ok := d.Details["k"]; ok || d.Details["j"] != 2 {
		t.Error("WithDetails replaces")
	}
	if e.Retryable || !e.AsRetryable().Retryable {
		t.Error("AsRetryable must copy")
	}
}

func TestResults(t *testing.T) {
	s := newServer(t)
	type none struct{}
	sch := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	reg := func(name string, out any) {
		if err := mcptool.Add(s, mcptool.Tool{Name: name, InputSchema: sch}, func(ctx context.Context, a none) (any, error) { return out, nil }); err != nil {
			t.Fatal(err)
		}
	}
	reg("value", map[string]any{"a": "<&>", "b": []int{1}})
	reg("nil", nil)
	reg("blocks", mcptool.Blocks(mcptool.Block{Type: "text", Text: "one"}, mcptool.Block{Type: "text", Text: "two"}))
	reg("image", mcptool.Image([]byte{1, 2, 3}, "image/png"))
	c := open(t, s)
	if got := text(t, call(t, c, "value", `{}`)); got != `{"a":"<&>","b":[1]}` {
		t.Errorf("value: %s (one line, HTML kept)", got)
	}
	if got := text(t, call(t, c, "nil", `{}`)); got != "null" {
		t.Errorf("nil: %s", got)
	}
	if r := call(t, c, "blocks", `{}`); len(r.Content) != 2 || !bytes.Contains(r.Content[1], []byte(`"two"`)) {
		t.Errorf("blocks: %s", r.Content)
	}
	if r := call(t, c, "image", `{}`); len(r.Content) != 1 || string(r.Content[0]) != `{"type":"image","data":"AQID","mimeType":"image/png"}` {
		t.Errorf("image: %s", r.Content)
	}
}

func TestMetaAndRaw(t *testing.T) {
	s := newServer(t)
	if err := mcptool.AddRaw(s, mcptool.Tool{Name: "raw", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"x":{}}}`)},
		func(ctx context.Context, a json.RawMessage) (any, error) {
			return map[string]any{"args": a, "work_dir": mcptool.Meta(ctx)["jp.nlink/work_dir"]}, nil
		}); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := c.CallTool(ctx, "raw", json.RawMessage(`{"x":1}`), map[string]any{"jp.nlink/work_dir": "/tmp/w"})
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, r); got != `{"args":{"x":1},"work_dir":"/tmp/w"}` {
		t.Errorf("got %s", got)
	}
	if mcptool.Meta(context.Background()) != nil {
		t.Error("Meta outside a call")
	}
}

// Design §1 and §2.6: names in messages are clipped; logs carry no content.
func TestClippingAndLogs(t *testing.T) {
	var logs bytes.Buffer
	s, err := mcptool.New(mcptool.Info{Name: "t", Version: "0"}, mcptool.Options{
		LogCalls: true, Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.Add(s, mcptool.Tool{Name: "echo", InputSchema: json.RawMessage(echoSchema)},
		func(ctx context.Context, a echoArgs) (any, error) { return a, nil }); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	long := strings.Repeat("é", 40) + `\u0001`
	e := toolError(t, call(t, c, "echo", `{"`+long+`":"secret-value"}`))
	arg, _ := e.Details["argument"].(string)
	if len(arg) > 64 || strings.ContainsRune(arg, 0x01) || strings.Contains(e.Message, "secret-value") || !strings.HasPrefix(arg, "éé") {
		t.Errorf("argument %q, message %q", arg, e.Message)
	}
	call(t, c, "echo", `{"text":"secret-text"}`)
	if !strings.Contains(logs.String(), "tool=echo") || strings.Contains(logs.String(), "secret") {
		t.Errorf("logs: %s", logs.String())
	}
}

// The nested-name walk parses a value once, so its cost is linear in the
// value however deep it nests (a recursive type at 4,000 levels). The
// earlier walk re-parsed every subtree: quadratic in the depth.
func TestDeepNestingIsLinear(t *testing.T) {
	s := newServer(t)
	if err := mcptool.Add(s, mcptool.Tool{Name: "tree", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"root":{"type":"object"}}}`)},
		func(ctx context.Context, a struct {
			Root node `json:"root"`
		}) (any, error) {
			return "ok", nil
		}); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	const depth = 4000
	var b strings.Builder
	b.WriteString(`{"root":`)
	for i := 0; i < depth; i++ {
		b.WriteString(`{"name":"n","children":[`)
	}
	b.WriteString(`{"name":"leaf"}`)
	for i := 0; i < depth; i++ {
		b.WriteString(`]}`)
	}
	b.WriteString(`}`)
	start := time.Now()
	if got := text(t, call(t, c, "tree", b.String())); got != `"ok"` {
		t.Fatalf("got %s", got)
	}
	if took := time.Since(start); took > 10*time.Second { // the allocation test is the tight bound
		t.Errorf("a %d-level value took %v", depth, took)
	}
}

type hiddenInner struct {
	P string `json:"p"`
}

// Pre-release pass: an embedded pointer to an unexported struct cannot be set
// (encoding/json refuses it too); registration refuses it instead of the
// call panicking.
func TestEmbeddedPointerToUnexportedStructIsRefused(t *testing.T) {
	type outer struct {
		*hiddenInner
		Q string `json:"q"`
	}
	s := newServer(t)
	err := mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"p":{"type":"string"},"q":{"type":"string"}}}`)},
		func(ctx context.Context, a outer) (any, error) { return nil, nil })
	if err == nil {
		t.Fatal("registered a type whose embedded pointer cannot be set")
	}
}

// Pre-release pass: a typed nil *Error is answered as internal_error, not a
// protocol error.
func TestTypedNilErrorIsInternal(t *testing.T) {
	s := newServer(t)
	type none struct{}
	if err := mcptool.Add(s, mcptool.Tool{Name: "n", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(ctx context.Context, a none) (any, error) {
			var e *mcptool.Error
			return nil, e
		}); err != nil {
		t.Fatal(err)
	}
	if e := toolError(t, call(t, open(t, s), "n", `{}`)); e.Code != mcptool.CodeInternal {
		t.Errorf("%+v", e)
	}
}

// Design §1: only argument names go into messages; a map key is the caller's
// free text, so it is not echoed.
func TestMapKeysAreNotEchoed(t *testing.T) {
	c := echoServer(t)
	for _, args := range []string{
		`{"text":"x","by_name":{"SECRETKEY":{"Label":"x"}}}`,
		`{"text":"x","by_name":{"SECRETKEY":{"count":"x"}}}`,
	} {
		e := toolError(t, call(t, c, "echo", args))
		if strings.Contains(e.Message, "SECRETKEY") || e.Code != mcptool.CodeInvalidArguments || e.Details["argument"] != "by_name" {
			t.Errorf("%s: %+v", args, e)
		}
	}
}

type selfPointer *selfPointer

// A type that points to itself through pointers would make the walk endless;
// registration refuses it.
func TestSelfPointingTypeIsRefused(t *testing.T) {
	type args struct {
		P selfPointer `json:"p"`
	}
	done := make(chan error, 1)
	go func() {
		s := newServer(t)
		done <- mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"p":{}}}`)},
			func(ctx context.Context, a args) (any, error) { return nil, nil })
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("registered a self-pointing type")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("registration did not end")
	}
}

// opaqueHolder decodes itself into a map: its keys must not reach a message
// either (second pre-release pass).
type opaqueHolder struct{ m map[string]struct{ X int } }

func (o *opaqueHolder) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &o.m) }

func TestKeysInsideASelfDecodingTypeAreNotEchoed(t *testing.T) {
	s := newServer(t)
	type args struct {
		O opaqueHolder `json:"o"`
	}
	if err := mcptool.Add(s, mcptool.Tool{Name: "o", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"o":{"type":"object"}}}`)},
		func(ctx context.Context, a args) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	e := toolError(t, call(t, open(t, s), "o", `{"o":{"SECRETKEY":{"X":"s"}}}`))
	if strings.Contains(e.Message, "SECRETKEY") {
		t.Errorf("%+v", e)
	}
}

type selfSlice []selfSlice
type selfMap map[string]selfMap

// Recursion through a slice or a map is fine (encoding/json reads it); only a
// type pointing to itself with no container between is refused.
func TestRecursionThroughContainersRegisters(t *testing.T) {
	type args struct {
		S selfSlice `json:"s"`
		M selfMap   `json:"m"`
	}
	s := newServer(t)
	if err := mcptool.Add(s, mcptool.Tool{Name: "r", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"s":{},"m":{}}}`)},
		func(ctx context.Context, a args) (any, error) { return len(a.S), nil }); err != nil {
		t.Fatalf("refused: %v", err)
	}
	if got := text(t, call(t, open(t, s), "r", `{"s":[[[]],[]],"m":{"a":{"b":{}}}}`)); got != "2" {
		t.Errorf("got %s", got)
	}
}

// Automated security review: a pointer-only cycle behind a container
// ([]selfPointer) passed the check because a container came earlier in the
// chain, and the walk would loop forever on it.
func TestPointerCycleBehindAContainerIsRefused(t *testing.T) {
	type args struct {
		L []selfPointer `json:"l"`
	}
	done := make(chan error, 1)
	go func() {
		s := newServer(t)
		done <- mcptool.Add(s, mcptool.Tool{Name: "x", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"l":{}}}`)},
			func(ctx context.Context, a args) (any, error) { return nil, nil })
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("registered a pointer-only cycle behind a slice")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("registration did not end")
	}
}

// The defaults the servers rely on (design §2.1): one call at a time, and
// calls sent side by side wait in the queue rather than being refused as busy
// — 40 at once, more than the protocol module's own default of 16.
func TestTheDefaultsRunOneCallAtATimeAndQueueTheRest(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	running, most := 0, 0
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "slow", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(context.Context) (any, error) {
			mu.Lock()
			running++
			most = max(most, running)
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
			return "ok", nil
		}); err != nil {
		t.Fatal(err)
	}
	c := open(t, s)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			r, err := c.CallTool(ctx, "slow", nil, nil)
			if err == nil && r.IsError {
				err = fmt.Errorf("tool error %s", r.Content)
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("a call sent side by side failed: %v", err)
		}
	}
	if most != 1 {
		t.Errorf("%d calls ran at once, want 1", most)
	}
}

// Annotations reach tools/list as registered, a tool without them has none,
// and annotations that are not an object are a registration error.
func TestAnnotationsPassThrough(t *testing.T) {
	s := newServer(t)
	noop := func(context.Context) (any, error) { return mcptool.Text("ok"), nil }
	schema := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	ann := json.RawMessage(`{"readOnlyHint":true,"openWorldHint":true,"title":"<Fetch & read>"}`)
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "with", Description: "d", InputSchema: schema, Annotations: ann}, noop); err != nil {
		t.Fatal(err)
	}
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "without", Description: "d", InputSchema: schema}, noop); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`[1]`, `"x"`, `{`, `null`, ` `} {
		if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "bad", Description: "d", InputSchema: schema, Annotations: json.RawMessage(bad)}, noop); err == nil {
			t.Errorf("annotations %s were registered", bad)
		}
	}
	// Add and AddRaw carry them too.
	type none struct{}
	if err := mcptool.Add(s, mcptool.Tool{Name: "typed", Description: "d", InputSchema: schema, Annotations: ann},
		func(context.Context, none) (any, error) { return mcptool.Text("ok"), nil }); err != nil {
		t.Fatal(err)
	}
	if err := mcptool.AddRaw(s, mcptool.Tool{Name: "raw", Description: "d", InputSchema: schema, Annotations: ann},
		func(context.Context, json.RawMessage) (any, error) { return mcptool.Text("ok"), nil }); err != nil {
		t.Fatal(err)
	}
	if got := s.Tools(); len(got) != 4 || string(got[0].Annotations) != string(ann) || got[1].Annotations != nil {
		t.Errorf("Tools() = %+v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	list, err := open(t, s).ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]json.RawMessage{}
	for _, tl := range list.Tools {
		var def struct {
			Annotations json.RawMessage `json:"annotations"`
		}
		if err := json.Unmarshal(tl.Raw, &def); err != nil {
			t.Fatal(err)
		}
		seen[tl.Name] = def.Annotations
	}
	for _, name := range []string{"with", "typed", "raw"} {
		if string(seen[name]) != string(ann) {
			t.Errorf("%s: annotations %s, want %s", name, seen[name], ann)
		}
	}
	if seen["without"] != nil {
		t.Errorf("without: annotations %s, want none", seen["without"])
	}
	if _, ok := seen["bad"]; ok {
		t.Error("a refused tool was listed")
	}
}
