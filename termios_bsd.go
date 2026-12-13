//go:build darwin || freebsd || openbsd || netbsd || dragonfly

package main

import "syscall"

const (
	termiosGet = syscall.TIOCGETA
	termiosSet = syscall.TIOCSETA
)
