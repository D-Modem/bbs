// Package pty opens pseudo-terminals on Linux and macOS.
package pty

import (
	"os"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Open opens a pseudo-terminal of the given size: its master, and its
// slave. The slave is raw, so bytes go through as they are, both ways.
//
// rows, cols: the size of the terminal. Zero in either keeps the default.
func Open(rows, cols int) (*os.File, *os.File, error) {
	// the master, and the path of its slave (each system has its own way)
	m, name, err := openMaster()
	if err != nil {
		return nil, nil, err
	}
	s, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	if rows > 0 && cols > 0 {
		unix.IoctlSetWinsize(int(s.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	}
	term.MakeRaw(int(s.Fd()))
	return m, s, nil
}
