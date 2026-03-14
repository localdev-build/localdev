//go:build linux || darwin || freebsd || openbsd

// Source: https://github.com/seymourtang/go-reuse

package internal

import (
	"context"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

var listenerConfig = net.ListenConfig{
	Control: func(network, address string, conn syscall.RawConn) error {
		return conn.Control(func(fd uintptr) {
			if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
				panic(err)
			}
			if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1); err != nil {
				panic(err)
			}
		})
	},
}

// Listen return a new listener with reusable ports. This only works with UNIX platforms.
func Listen(network, address string) (net.Listener, error) {
	return listenerConfig.Listen(context.Background(), network, address)
}
