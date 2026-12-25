package pty

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const (
	ptmxPath    = "/dev/ptmx"
	masterFlags = unix.O_RDWR | unix.O_NOCTTY | unix.O_CLOEXEC | unix.O_NONBLOCK
	slaveFlags  = unix.O_RDWR | unix.O_NOCTTY | unix.O_CLOEXEC
)

func open(cols, rows int) (*os.File, *os.File, error) {
	fd, err := unix.Open(ptmxPath, masterFlags, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", ptmxPath, err)
	}
	slave, err := openSlave(fd, cols, rows)
	if err != nil {
		_ = unix.Close(fd)
		return nil, nil, err
	}
	// os.NewFile adds a descriptor that is already non-blocking to the runtime
	// poller, which lets Close interrupt a pending Read.
	return os.NewFile(uintptr(fd), ptmxPath), slave, nil
}

func openSlave(master, cols, rows int) (*os.File, error) {
	name, err := unlockSlave(master)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Open(name, slaveFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	if err := setSize(fd, cols, rows); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func setSize(fd, cols, rows int) error {
	//nolint:gosec // G115: callers pass sizes within protocol.MaxDimension
	ws := &unix.Winsize{Col: uint16(cols), Row: uint16(rows)}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, ws); err != nil {
		return fmt.Errorf("set terminal size: %w", err)
	}
	return nil
}
