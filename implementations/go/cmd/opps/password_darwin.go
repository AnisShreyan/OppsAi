package main

import "golang.org/x/sys/unix"

const (
	getTerminalMode = unix.TIOCGETA
	setTerminalMode = unix.TIOCSETA
)

func flushTerminalInput(fd int) error {
	return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, unix.TCIFLUSH)
}
