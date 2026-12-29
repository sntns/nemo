//go:build windows

package store

import (
	"errors"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/sntns/nemo/pkg/errdefs"
)

// openLockFile opens the lock file, or creates it. It refuses a symbolic link: the lock would
// replace the content of another file.
func openLockFile(path string) (*os.File, error) {
	information, err := os.Lstat(path)
	if err == nil && information.Mode()&os.ModeSymlink != 0 {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s is a symbolic link, and the lock would replace the content of the file that it points to. Remove this link, then run the command again", path)
	}
	// A root also refuses a link to another folder that is created after this check.
	folder, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	return folder.OpenFile(filepath.Base(path), os.O_RDWR|os.O_CREATE, 0o600)
}

// flock locks a file, or returns false if it is already locked. It does not wait.
// Windows unlocks the file when the process ends.
//
// Nobody can read the bytes that are locked. So this locks only the last byte that a file
// can have, and the other nemo can read who has the lock.
func flock(file *os.File) (bool, error) {
	lastByte := &windows.Overlapped{Offset: math.MaxUint32, OffsetHigh: math.MaxUint32}
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, lastByte)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// funlock unlocks the file. If the file is only closed, Windows may unlock it later.
func funlock(file *os.File) error {
	lastByte := &windows.Overlapped{Offset: math.MaxUint32, OffsetHigh: math.MaxUint32}
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, lastByte)
}
