//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetStdHandle               = kernel32.NewProc("GetStdHandle")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
)

const (
	enableProcessedInput = 0x0001
	enableLineInput      = 0x0002
	enableEchoInput      = 0x0004
	enableWindowInput    = 0x0008
	enableMouseInput     = 0x0010
	enableQuickEditMode  = 0x0040
	stdOutputHandle      = ^uint32(11) + 1 // -11
	stdInputHandle       = ^uint32(7) + 1  // -7
)

type coord struct{ X, Y int16 }
type smallRect struct{ Left, Top, Right, Bottom int16 }
type consoleScreenBufferInfo struct {
	size              coord
	cursorPos         coord
	attributes        uint16
	window            smallRect
	maximumWindowSize coord
}

func stdHandle(which uint32) syscall.Handle {
	h, _ := procGetStdHandle.Call(uintptr(which))
	return syscall.Handle(h)
}

func isTerminal(fd uintptr) bool {
	var mode uint32
	h := stdHandle(uint32(fd))
	r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode)))
	return r != 0
}

func termSize(fd uintptr) (int, int, bool) {
	var info consoleScreenBufferInfo
	h := stdHandle(uint32(fd))
	r, _, _ := procGetConsoleScreenBufferInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&info)))
	if r == 0 || info.size.X <= 0 || info.size.Y <= 0 {
		return 0, 0, false
	}
	return int(info.size.X), int(info.size.Y), true
}

func consoleMode(h syscall.Handle) (uint32, bool) {
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode)))
	return mode, r != 0
}

func makeRaw(fd int) (func(), error) {
	h := stdHandle(uint32(fd))
	mode, ok := consoleMode(h)
	if !ok {
		return nil, errErr("cannot read console mode")
	}
	raw := mode &^ (enableLineInput | enableEchoInput | enableProcessedInput |
		enableQuickEditMode | enableMouseInput | enableWindowInput)
	if r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(raw)); r == 0 {
		return nil, errErr("cannot set console mode")
	}
	restored := false
	return func() {
		if restored {
			return
		}
		restored = true
		procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	}, nil
}

func sigList() []os.Signal {
	return []os.Signal{os.Interrupt}
}

func winchSignal() os.Signal     { return os.Interrupt } // never delivered; the tick covers resizes
func interruptSignal() os.Signal { return os.Interrupt }
