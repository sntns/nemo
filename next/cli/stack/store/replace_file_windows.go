//go:build windows

package store

import (
	"errors"
	"time"

	"github.com/moby/sys/atomicwriter"
	"golang.org/x/sys/windows"
)

const (
	replaceTimeout    = 2 * time.Second
	replaceRetryDelay = 20 * time.Millisecond
)

// replaceFile writes a file at once: nobody reads half of it. Windows refuses to replace a
// file that another program reads, such as another nemo or an antivirus. So this tries
// again for a short time, as the go command does.
func replaceFile(path string, content []byte) error {
	deadline := time.Now().Add(replaceTimeout)
	for {
		err := atomicwriter.WriteFile(path, content, 0o600)
		isInUse := errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
		if !isInUse || time.Now().After(deadline) {
			return err
		}
		time.Sleep(replaceRetryDelay)
	}
}
