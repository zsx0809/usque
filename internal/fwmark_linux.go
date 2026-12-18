//go:build linux

package internal

import "syscall"

// Control returns a Dialer.Control that applies Mark via SO_MARK.
// Returns nil when Mark is 0.
func Control() func(network, address string, c syscall.RawConn) error {
	if Mark == 0 {
		return nil
	}
	return func(network, address string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, int(Mark))
		}); err != nil {
			return err
		}
		return serr
	}
}
