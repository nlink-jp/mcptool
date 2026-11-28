package workdir_test

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/workdir"
)

// resolveWithMeta serves one tool that resolves "" and calls it with meta.
func resolveWithMeta(t *testing.T, r workdir.Resolver, meta map[string]json.RawMessage) (string, error) {
	t.Helper()
	s, err := mcptool.New(mcptool.Info{Name: "t", Version: "0"}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptool.AddNoArgs(s, mcptool.Tool{Name: "wd", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(ctx context.Context) (any, error) { return r.Resolve(ctx, "") }); err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan struct{})
	go func() { _ = s.Serve(context.Background(), inR, outW); _ = outW.Close(); close(done) }()
	defer func() { _ = inW.Close(); <-done }()
	conn, err := client.NewLineConn(outR, inW, func() { _ = inW.Close() }, client.LineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := client.Open(ctx, conn, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	for k, v := range meta {
		m[k] = v
	}
	res, err := c.CallTool(ctx, "wd", json.RawMessage(`{}`), m)
	if err != nil {
		t.Fatal(err)
	}
	var block struct{ Text string }
	_ = json.Unmarshal(res.Content[0], &block)
	if res.IsError {
		var e mcptool.Error
		_ = json.Unmarshal([]byte(block.Text), &e)
		return "", &e
	}
	var dir string
	_ = json.Unmarshal([]byte(block.Text), &dir)
	return dir, nil
}
