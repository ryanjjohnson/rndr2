//go:build !windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// termiosGet/termiosSet are the per-OS ioctl request numbers, defined in
// termios_bsd.go and termios_linux.go.

func termIoctl(fd int, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func isTerminal(fd uintptr) bool {
	var ws struct{ Row, Col, X, Y uint16 }
	return termIoctl(int(fd), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)) == nil
}

func termSize(fd uintptr) (int, int, bool) {
	var ws struct{ Row, Col, X, Y uint16 }
	if err := termIoctl(int(fd), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, false
	}
	if ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}

func makeRaw(fd int) (func(), error) {
	var old syscall.Termios
	if err := termIoctl(fd, termiosGet, unsafe.Pointer(&old)); err != nil {
		return nil, errErr("cannot read terminal mode: %v", err)
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := termIoctl(fd, termiosSet, unsafe.Pointer(&raw)); err != nil {
		return nil, errErr("cannot set terminal mode: %v", err)
	}
	restored := false
	return func() {
		if restored {
			return
		}
		restored = true
		termIoctl(fd, termiosSet, unsafe.Pointer(&old))
	}, nil
}

func sigList() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGWINCH}
}

func winchSignal() os.Signal     { return syscall.SIGWINCH }
func interruptSignal() os.Signal { return os.Interrupt }
