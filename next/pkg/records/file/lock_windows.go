//go:build windows

package file

import (
	"os"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// flock always returns an error: on Windows it would need LockFileEx.
func flock(*os.File) (bool, error) {
	return false, errdefs.Errorf(errdefs.ErrNotImplemented, "records in a folder are not supported on Windows yet")
}
