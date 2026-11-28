package mcptool_test

import (
	"context"
	"encoding/json"
	"log"
	"testing"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
	"github.com/nlink-jp/mcptool/tooltest"
)

// The starting point for a new server (design §8): one tool, its arguments
// as a Go type, its schema written by hand and closed.

type echoInput struct {
	Text string `json:"text"`
}

const echoInputSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["text"],
  "properties": {"text": {"type": "string", "description": "The text to echo."}}
}`

func newEchoServer() (*mcptool.Server, error) {
	s, err := mcptool.New(mcptool.Info{Name: "echo", Version: "v0.1.0", Instructions: "echo returns its text."}, mcptool.Options{})
	if err != nil {
		return nil, err
	}
	err = mcptool.Add(s, mcptool.Tool{Name: "echo", Description: "Return the text.", InputSchema: json.RawMessage(echoInputSchema)},
		func(ctx context.Context, in echoInput) (any, error) {
			if in.Text == "" {
				return nil, mcptool.NewError(mcptool.CodeInvalidArguments, "text must not be empty").With("argument", "text")
			}
			return mcptool.Text(in.Text), nil
		})
	return s, err
}

// Example is a server's main: build it, then serve stdio until the input
// ends or a signal arrives.
func Example() {
	s, err := newEchoServer()
	if err != nil {
		log.Fatal(err)
	}
	if err := serve.Run(context.Background(), s, serve.Options{}); err != nil {
		log.Fatal(err)
	}
}

// Its tests: the three probe clients, and the tool over a pipe.
func TestTheExampleServer(t *testing.T) {
	build := func(t testing.TB) *mcptool.Server {
		s, err := newEchoServer()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	tooltest.ProbeMatrix(t, build)
	c := tooltest.Open(t, build)
	if got := text(t, tooltest.Call(t, c, "echo", `{"text":"hi"}`)); got != "hi" {
		t.Errorf("echo: %q", got)
	}
	if e, ok := tooltest.ToolError(tooltest.Call(t, c, "echo", `{"text":""}`)); !ok || e.Details["argument"] != "text" {
		t.Errorf("empty text: %+v", e)
	}
}
