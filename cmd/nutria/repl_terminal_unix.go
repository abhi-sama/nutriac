//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"unsafe"
)

const replEditableTerminal = true

func replTermios(f *os.File, request uintptr, state *syscall.Termios) error {
	var errno syscall.Errno
	for {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(unsafe.Pointer(state)))
		if errno != syscall.EINTR {
			break
		}
	}
	if errno != 0 {
		return errno
	}
	return nil
}

func isREPLTerminal(f *os.File) bool {
	var t syscall.Termios
	return replTermios(f, replGetTermios, &t) == nil
}

func startREPLTerminal(f *os.File, onRestore func()) (func(), error) {
	var original syscall.Termios
	if err := replTermios(f, replGetTermios, &original); err != nil {
		return nil, fmt.Errorf("cannot read terminal settings: %w", err)
	}
	state := original
	state.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN
	state.Iflag &^= syscall.IXON | syscall.IXOFF | syscall.ICRNL | syscall.INLCR | syscall.IGNCR
	state.Cc[syscall.VMIN], state.Cc[syscall.VTIME] = 1, 0

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	if err := replTermios(f, replSetTermios, &state); err != nil {
		signal.Stop(signals)
		return nil, fmt.Errorf("cannot set terminal input mode: %w", err)
	}
	done := make(chan struct{})
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			if onRestore != nil {
				onRestore()
			}
			_ = replTermios(f, replSetTermios, &original)
			signal.Stop(signals)
			close(done)
		})
	}
	go func() {
		select {
		case s := <-signals:
			cleanup()
			os.Exit(128 + int(s.(syscall.Signal)))
		case <-done:
		}
	}()
	return cleanup, nil
}

func replTerminalColumns(f *os.File) int {
	var size [4]uint16
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	if errno != 0 {
		return 0
	}
	return int(size[1])
}
