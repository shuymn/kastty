package pty

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func unlockSlave(master int) (string, error) {
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		return "", fmt.Errorf("unlock slave: %w", err)
	}
	n, err := unix.IoctlGetUint32(master, unix.TIOCGPTN)
	if err != nil {
		return "", fmt.Errorf("get slave number: %w", err)
	}
	return fmt.Sprintf("/dev/pts/%d", n), nil
}
