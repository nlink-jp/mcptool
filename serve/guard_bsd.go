//go:build unix && !linux

package serve

import "syscall"

func pointAt(oldfd, newfd int) error { return syscall.Dup2(oldfd, newfd) }
