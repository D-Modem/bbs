//go:build !windows

package geoip

import "os"

// openShared opens a file to read. On this system, another program can
// replace or remove the file while it is open.
func openShared(path string) (*os.File, error) {
	return os.Open(path)
}
