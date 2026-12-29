//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"

	"github.com/sntns/nemo/pkg/errdefs"
)

// openLockFile opens the lock file, or creates it. It refuses a symbolic link: the lock would
// replace the content of another file.
func openLockFile(path string) (*os.File, error) {
	lockFile, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, syscall.ELOOP) {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s is a symbolic link, and the lock would replace the content of the file that it points to. Remove this link, then run the command again", path)
	}
	return lockFile, err
}

// flock locks a file, or returns false if it is already locked. It does not wait.
// The kernel unlocks the file when the process ends.
func flock(file *os.File) (bool, error) {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func funlock(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
}
