package workdir_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"
	"github.com/nlink-jp/mcptool/workdir"
)

// A tool that lists work_dir in required (organization ADR-021 §3) still
// takes the work directory from _meta when the argument is left out — §2's
// order is the argument, then _meta, then work_dir_required — and only
// work_dir is excused that way (design §2.3 rule 3, v0.1.4).
func TestARequiredWorkDirMayComeFromMeta(t *testing.T) {
	r, home := resolver(t)
	dir := filepath.Join(home, "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	type args struct {
		WorkDir string `json:"work_dir"`
		ID      string `json:"id"`
	}
	c := tooltest.Open(t, func(t testing.TB) *mcptool.Server {
		s, err := mcptool.New(mcptool.Info{Name: "t", Version: "0"}, mcptool.Options{})
		if err != nil {
			t.Fatal(err)
		}
		schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["work_dir","id"],
			"properties":{"work_dir":{"type":"string"},"id":{"type":"string"}}}`)
		if err := mcptool.Add(s, mcptool.Tool{Name: "wd", InputSchema: schema}, func(ctx context.Context, a args) (any, error) {
			return r.Resolve(ctx, a.WorkDir)
		}); err != nil {
			t.Fatal(err)
		}
		return s
	})
	call := func(args string, meta map[string]any) (string, *mcptool.Error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := c.CallTool(ctx, "wd", json.RawMessage(args), meta)
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := tooltest.ToolError(res); ok {
			return "", e
		}
		var block struct{ Text string }
		var got string
		if err := json.Unmarshal(res.Content[0], &block); err != nil || json.Unmarshal([]byte(block.Text), &got) != nil {
			t.Fatalf("result %s", res.Content[0])
		}
		return got, nil
	}
	meta := map[string]any{workdir.MetaKey: dir}

	for _, args := range []string{`{"id":"x"}`, `{"work_dir":null,"id":"x"}`} {
		if got, e := call(args, meta); e != nil || got != want {
			t.Errorf("%s with _meta: %q %+v, want %q", args, got, e, want)
		}
	}
	if got, e := call(`{"work_dir":"`+dir+`","id":"x"}`, map[string]any{workdir.MetaKey: "/elsewhere"}); e != nil || got != want {
		t.Errorf("the argument does not win over _meta: %q %+v", got, e)
	}
	for _, c := range []struct {
		name string
		args string
		meta map[string]any
		arg  string
	}{
		{"no _meta", `{"id":"x"}`, nil, "work_dir"},
		{"_meta null", `{"id":"x"}`, map[string]any{workdir.MetaKey: nil}, "work_dir"},
		{"_meta of another key", `{"id":"x"}`, map[string]any{"other": dir}, "work_dir"},
		{"another required name", `{}`, meta, "id"},
	} {
		if _, e := call(c.args, c.meta); e == nil || e.Code != mcptool.CodeMissingArgument || e.Details["argument"] != c.arg {
			t.Errorf("%s: %+v, want missing_argument naming %q", c.name, e, c.arg)
		}
	}
}
