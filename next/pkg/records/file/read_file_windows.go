//go:build windows

package file

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// readFile reads a file. Windows refuses it while another nemo replaces the file. So this
// tries again for a short time, as the go command does.
func readFile(path string) ([]byte, error) {
	deadline := time.Now().Add(replaceTimeout)
	for {
		content, err := os.ReadFile(path)
		isInUse := errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
		if !isInUse || time.Now().After(deadline) {
			return content, err
		}
		time.Sleep(replaceRetryDelay)
	}
}
