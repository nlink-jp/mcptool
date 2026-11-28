//go:build linux

package serve

import "syscall"

// linux/arm64 has no Dup2; Dup3 exists on every linux architecture.
func pointAt(oldfd, newfd int) error { return syscall.Dup3(oldfd, newfd, 0) }
