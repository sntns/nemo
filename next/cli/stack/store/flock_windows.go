//go:build windows

package store

import (
	"os"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// flock always returns an error: on Windows it would need LockFileEx.
func flock(*os.File) (bool, error) {
	return false, errdefs.Errorf(errdefs.ErrNotImplemented, "saved stacks are not supported on Windows yet: give the manifest with -f FILE")
}
