//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"
)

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
