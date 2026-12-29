package pty

import (
	"testing"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// TestOpen: the slave is a raw terminal of the given size, and bytes
// written on the master come out on the slave unchanged.
func TestOpen(t *testing.T) {
	m, s, err := Open(24, 80)
	if err != nil {
		t.Skip("no pty:", err)
	}
	defer m.Close()
	defer s.Close()
	if !term.IsTerminal(int(s.Fd())) {
		t.Fatal("slave is not a terminal")
	}
	ws, err := unix.IoctlGetWinsize(int(s.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Row != 24 || ws.Col != 80 {
		t.Errorf("size %+v, %v", ws, err)
	}
	if _, err := m.Write([]byte("a\r\x03")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if n, err := s.Read(buf); err != nil || string(buf[:n]) != "a\r\x03" {
		t.Errorf("read %q, %v", buf[:n], err)
	}
}
