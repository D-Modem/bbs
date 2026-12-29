package pty

import (
	"bytes"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openMaster opens a pseudo-terminal master on macOS, then grants and
// unlocks it (grantpt and unlockpt). It gives the master and the path of
// its slave (ptsname).
func openMaster() (*os.File, string, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", err
	}
	fd := m.Fd()
	if err := ioctl(fd, unix.TIOCPTYGRANT, 0); err != nil {
		m.Close()
		return nil, "", fmt.Errorf("grantpt: %w", err)
	}
	if err := ioctl(fd, unix.TIOCPTYUNLK, 0); err != nil {
		m.Close()
		return nil, "", fmt.Errorf("unlockpt: %w", err)
	}
	// TIOCPTYGNAME writes the slave's path, NUL-terminated, into 128 bytes
	var name [128]byte
	if err := ioctl(fd, unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); err != nil {
		m.Close()
		return nil, "", fmt.Errorf("ptsname: %w", err)
	}
	n := bytes.IndexByte(name[:], 0)
	if n < 0 {
		n = len(name)
	}
	return m, string(name[:n]), nil
}

// ioctl does an ioctl request on fd with arg, and gives its error.
func ioctl(fd uintptr, req uint, arg uintptr) error {
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, fd, uintptr(req), arg); e != 0 {
		return e
	}
	return nil
}
