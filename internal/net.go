package internal

import (
	"errors"
	"fmt"
	"net"
	"syscall"
)

// Listen opens a TCP listener on address. what names the listener in errors (e.g. "web server
// (-server)"), so a port conflict tells the user which flag to change.
//
// It deliberately doesn't set SO_REUSEPORT: with it, a second ldev could bind the same port and
// silently receive part of the first one's telemetry.
func Listen(address, what string) (net.Listener, error) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, fmt.Errorf("%s: %s is already in use (is another ldev running?)", what, address)
		}
		return nil, fmt.Errorf("%s: could not listen on %s: %w", what, address, err)
	}
	return l, nil
}

// CheckPortFree reports an error if address can't be listened on right now. It is used for ports
// that a child process (the collector) will bind, so ldev can fail with a clear message instead.
func CheckPortFree(address, what string) error {
	l, err := Listen(address, what)
	if err != nil {
		return err
	}
	return l.Close()
}
