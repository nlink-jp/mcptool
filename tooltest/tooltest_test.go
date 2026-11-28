package tooltest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"
)

type echoArgs struct {
	Text string `json:"text"`
}

func echo(t testing.TB) *mcptool.Server {
	s, err := mcptool.New(mcptool.Info{Name: "echo", Version: "0", Instructions: "Echoes text."}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.Add(s, mcptool.Tool{Name: "echo", Description: "Echo the text.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string"}}}`)},
		func(ctx context.Context, a echoArgs) (any, error) { return mcptool.Text(a.Text), nil }); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOpenCallAndToolError(t *testing.T) {
	c := tooltest.Open(t, echo)
	if c.Instructions() != "Echoes text." {
		t.Errorf("instructions %q", c.Instructions())
	}
	r := tooltest.Call(t, c, "echo", `{"text":"hi"}`)
	if _, isErr := tooltest.ToolError(r); isErr || len(r.Content) != 1 {
		t.Fatalf("result %+v", r)
	}
	e, ok := tooltest.ToolError(tooltest.Call(t, c, "echo", `{}`))
	if !ok || e.Code != mcptool.CodeMissingArgument {
		t.Errorf("error %+v %v", e, ok)
	}
}

func TestProbeMatrix(t *testing.T) { tooltest.ProbeMatrix(t, echo) }

func TestSchemaContract(t *testing.T) {
	s, _ := mcptool.New(mcptool.Info{Name: "x", Version: "0"}, mcptool.Options{})
	type wd struct {
		WorkDir string `json:"work_dir"`
	}
	_ = mcptool.Add(s, mcptool.Tool{Name: "good", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["work_dir"],"properties":{"work_dir":{"type":"string"}}}`)},
		func(ctx context.Context, a wd) (any, error) { return nil, nil })
	tooltest.SchemaContract(t, s, tooltest.Contract{PathTools: []string{"good"}})

	// The failing side, on a recorder: a path tool without a required
	// work_dir, and a retired spelling in a description.
	_ = mcptool.Add(s, mcptool.Tool{Name: "bad", Description: "Pass workspace_root.", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"work_dir":{"type":"string"}}}`)},
		func(ctx context.Context, a wd) (any, error) { return nil, nil })
	rec := &recorder{TB: t}
	tooltest.SchemaContract(rec, s, tooltest.Contract{PathTools: []string{"good", "bad", "missing"}})
	if len(rec.msgs) != 3 {
		t.Errorf("want 3 failures (retired spelling, work_dir not required, missing tool), got %v", rec.msgs)
	}
}

// recorder records Errorf instead of failing the test.
type recorder struct {
	testing.TB
	msgs []string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, a ...any) {
	r.msgs = append(r.msgs, fmt.Sprintf(format, a...))
}

// OpenWith passes the client's options: with CancelNotice, a call whose ctx
// ends sends notifications/cancelled, and the handler's ctx is cancelled.
func TestOpenWithPassesTheClientOptions(t *testing.T) {
	cancelled := make(chan struct{})
	build := func(t testing.TB) *mcptool.Server {
		s, err := mcptool.New(mcptool.Info{Name: "slow", Version: "0"}, mcptool.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "wait", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
			func(ctx context.Context) (any, error) {
				<-ctx.Done()
				close(cancelled)
				return nil, ctx.Err()
			}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	c := tooltest.OpenWith(t, build, client.Options{CancelNotice: true})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.CallTool(ctx, "wait", json.RawMessage(`{}`), nil); err == nil {
		t.Fatal("the call returned a result")
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler's ctx was not cancelled: the option did not reach the client")
	}
}
