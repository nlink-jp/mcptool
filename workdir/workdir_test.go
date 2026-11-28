package workdir_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/workdir"
)

func resolver(t *testing.T) (workdir.Resolver, string) {
	t.Helper()
	home := t.TempDir()
	return workdir.New(pgwd.Options{Home: home, RequiredHint: "Results come back as paths."}), home
}

func TestResolveFromArgumentAndMeta(t *testing.T) {
	r, home := resolver(t)
	dir := filepath.Join(home, "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if got, err := r.Resolve(context.Background(), dir); err != nil || got != want {
		t.Errorf("argument: %q %v", got, err)
	}
	// _meta reaches Resolve through the call's context: drive a real call.
	got, err := resolveWithMeta(t, r, map[string]json.RawMessage{workdir.MetaKey: json.RawMessage(`"` + dir + `"`)})
	if err != nil || got != want {
		t.Errorf("meta: %q %v", got, err)
	}
}

func TestRefusalsAreMcptoolErrors(t *testing.T) {
	r, home := resolver(t)
	cases := []struct {
		arg  string
		code string
	}{
		{"", workdir.CodeRequired},
		{"relative/path", workdir.CodeInvalid},
		{filepath.Join(home, "missing"), workdir.CodeNotFound},
		{home, workdir.CodeDenied}, // $HOME itself
	}
	for _, c := range cases {
		_, err := r.Resolve(context.Background(), c.arg)
		var e *mcptool.Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%q: %v", c.arg, err)
			continue
		}
		// The same code, message and details as pathguard's refusal.
		_, perr := pgwd.NewResolver(pgwd.Options{Home: home, RequiredHint: "Results come back as paths."}).Resolve(c.arg, nil)
		var pe *pgwd.Error
		if !errors.As(perr, &pe) || pe.Message != e.Message || len(pe.Details) != len(e.Details) {
			t.Errorf("%q: pathguard %v, mcptool %+v", c.arg, perr, e)
		}
	}
}

// Design §9: the copies' adapter kept pathguard's reason (chrome-pilot puts it
// into details.reason); LocalPath returns it unchanged.
func TestLocalPathKeepsTheReason(t *testing.T) {
	r, home := resolver(t)
	secret := filepath.Join(home, ".ssh", "id_ed25519")
	reason, why := r.LocalPath(secret, secret)
	preason, pwhy := pgwd.NewResolver(pgwd.Options{Home: home}).LocalPath(secret, secret)
	if reason == "" || reason != preason || why != pwhy {
		t.Errorf("mcptool %q %q, pathguard %q %q", reason, why, preason, pwhy)
	}
	if reason, _ := r.OutboundPath(secret, secret); reason == "" {
		t.Error("outbound allowed a key")
	}
}

func TestCheckBeneath(t *testing.T) {
	r, home := resolver(t)
	err := r.CheckBeneath(filepath.Join(home, ".ssh"))
	var e *mcptool.Error
	if !errors.As(err, &e) || e.Code != workdir.CodeDenied {
		t.Errorf("got %v", err)
	}
}

// Migration policy §8: the pass-throughs four servers copied answer as
// pathguard does.
func TestWhereAndSensitive(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(real)
	if got := workdir.Where(link); got != want {
		t.Errorf("Where(link) = %q, want %q", got, want)
	}
	if got := workdir.Where(filepath.Join(link, "missing")); got != filepath.Join(want, "missing") {
		t.Errorf("Where of a missing file %q", got)
	}
	home, _ := os.UserHomeDir()
	key := filepath.Join(home, ".ssh", "id_ed25519")
	if got, p := workdir.Sensitive(key), pgwd.Sensitive(key); got == "" || got != p {
		t.Errorf("Sensitive %q, pathguard %q", got, p)
	}
	if got, p := workdir.SensitiveOutbound(key), pgwd.SensitiveOutbound(key); got == "" || got != p {
		t.Errorf("SensitiveOutbound %q, pathguard %q", got, p)
	}
	if got := workdir.Sensitive(real); got != "" {
		t.Errorf("a plain directory is sensitive: %q", got)
	}
}
