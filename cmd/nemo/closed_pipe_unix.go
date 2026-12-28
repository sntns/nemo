//go:build unix

package main

import (
	"errors"
	"syscall"
)

// isClosedPipe reports whether a write failed because the reader of the pipe has left.
func isClosedPipe(err error) bool {
	return errors.Is(err, syscall.EPIPE)
}
