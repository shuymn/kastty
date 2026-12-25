package pty

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const ttyNameSize = 128

func unlockSlave(master int) (string, error) {
	if err := unix.IoctlSetInt(master, unix.TIOCPTYGRANT, 0); err != nil {
		return "", fmt.Errorf("grant slave: %w", err)
	}
	if err := unix.IoctlSetInt(master, unix.TIOCPTYUNLK, 0); err != nil {
		return "", fmt.Errorf("unlock slave: %w", err)
	}
	var name [ttyNameSize]byte
	if _, _, errno := unix.Syscall(
		unix.SYS_IOCTL, //nolint:staticcheck // SA1019: x/sys wraps no ioctl that returns a string
		uintptr(master),
		unix.TIOCPTYGNAME,
		uintptr(unsafe.Pointer(&name)),
	); errno != 0 {
		return "", fmt.Errorf("get slave name: %w", errno)
	}
	return unix.ByteSliceToString(name[:]), nil
}
