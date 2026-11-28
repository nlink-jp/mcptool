//go:build unix

package serve_test

import (
	"bytes"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/nlink-jp/mcptool/serve"
)

// Design §4, §9: in a child process, GuardStdout's file carries the stream
// while a write to fd 1 (what a linked C library does) reaches stderr, and
// the file is close-on-exec.
func TestGuardStdout(t *testing.T) {
	if os.Getenv("MCPTOOL_GUARD_CHILD") == "1" {
		f, err := serve.GuardStdout()
		if err != nil {
			os.Exit(2)
		}
		_, _ = syscall.Write(1, []byte("C-LIBRARY\n"))
		_, _ = f.Write([]byte("MCP-STREAM\n"))
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			_, _ = f.Write([]byte("NOT-CLOEXEC\n"))
		}
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestGuardStdout$")
	cmd.Env = append(os.Environ(), "MCPTOOL_GUARD_CHILD=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("child: %v (stderr %q)", err, stderr.String())
	}
	if stdout.String() != "MCP-STREAM\n" {
		t.Errorf("stdout %q: only the stream belongs there", stdout.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("C-LIBRARY")) {
		t.Errorf("stderr %q: the library's write is missing", stderr.String())
	}
}
