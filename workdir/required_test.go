package workdir_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"
	"github.com/nlink-jp/mcptool/workdir"
)

// A tool that lists work_dir in required (organization ADR-021 §3) still
// takes the work directory from _meta when the argument is left out, and
// with neither answers §4's work_dir_required with the server's sentence —
// §2's order is the argument, then _meta, then work_dir_required. Only
// work_dir is excused from the required check (design §2.3 rule 3, v0.1.5).
// v0.1.4 answered missing_argument when _meta did not name it either.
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
	}{
		{"no _meta", `{"id":"x"}`, nil},
		{"work_dir null, no _meta", `{"work_dir":null,"id":"x"}`, nil},
		{"_meta null", `{"id":"x"}`, map[string]any{workdir.MetaKey: nil}},
		{"_meta of another key", `{"id":"x"}`, map[string]any{"other": dir}},
	} {
		_, e := call(c.args, c.meta)
		if e == nil || e.Code != pgwd.CodeRequired || !strings.Contains(e.Message, "Results come back as paths.") {
			t.Errorf("%s: %+v, want %s with the server's sentence", c.name, e, pgwd.CodeRequired)
		}
	}
	if _, e := call(`{}`, meta); e == nil || e.Code != mcptool.CodeMissingArgument || e.Details["argument"] != "id" {
		t.Errorf("another required name: %+v, want missing_argument naming \"id\"", e)
	}
}
