//go:build !linux

package internal

import "syscall"

// Control is a no-op on non-Linux platforms (SO_MARK is Linux-only).
func Control() func(network, address string, c syscall.RawConn) error {
	if Mark == 0 && SockBuf == 0 {
		return nil
	}
	return func(network, address string, c syscall.RawConn) error { return nil }
}
