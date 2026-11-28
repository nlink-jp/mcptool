//go:build unix

package serve

import (
	"os"
	"syscall"
)

// GuardStdout keeps stdout for the MCP stream: it duplicates fd 1 (the
// duplicate close-on-exec, so no child inherits the stream), returns the
// duplicate, and points fd 1 at stderr, so whatever a linked C library
// writes to stdout goes to stderr (design §4). Call it before such a library
// first writes, and pass the returned file as Options.Stdout. Call it once: a
// second call would duplicate stderr.
func GuardStdout() (*os.File, error) {
	// Hold ForkLock between the duplicate and close-on-exec, so an exec
	// running at the same time cannot hand the stream to a child.
	syscall.ForkLock.RLock()
	saved, err := syscall.Dup(1)
	if err == nil {
		syscall.CloseOnExec(saved)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	if err := pointAt(2, 1); err != nil {
		_ = syscall.Close(saved)
		return nil, err
	}
	return os.NewFile(uintptr(saved), "mcp-stdout"), nil
}
