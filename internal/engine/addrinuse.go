//go:build !windows

package engine

import (
	"errors"
	"syscall"
)

// addrInUse reports whether err is a port another program holds.
func addrInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }
