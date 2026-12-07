package engine

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// addrInUse reports whether err is a port another program holds. Windows
// says so with its own code, WSAEADDRINUSE: syscall.EADDRINUSE there is
// one Go makes up, which no listen returns.
func addrInUse(err error) bool {
	return errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, syscall.EADDRINUSE)
}
