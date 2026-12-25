// Package file saves the records in a folder. The folder has the document,
// which only its owner can read, and a lock file, which nemo locks with flock.
// The lock ends when its process ends. On some network file systems, the other
// machines do not see a flock. A folder on such a file system must be used by
// one machine at a time.
package file

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/moby/sys/atomicwriter"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// Scheme is the scheme of the locations of this backend.
const Scheme = "file"

const (
	documentFileName = "stack.json"
	lockFileName     = "stack.json.lock"
)

var (
	_ records.Backend     = (*Backend)(nil)
	_ records.StackLister = (*Backend)(nil)
)

// Backend is the records.Backend of a folder.
type Backend struct {
	folder string
	// lockFile is open while this Backend holds the lock.
	lockFile *os.File
	lockID   string
}

// Open returns the backend of a folder.
func Open(location records.Location) (records.Backend, error) {
	return New(location.Path), nil
}

// New returns the backend of a folder.
func New(folder string) *Backend {
	return &Backend{folder: folder}
}

func (b *Backend) Describe() string {
	return b.folder
}

func (b *Backend) Get(context.Context) ([]byte, error) {
	document, err := os.ReadFile(filepath.Join(b.folder, documentFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no records in %s", b.folder)
	}
	if err != nil {
		return nil, err
	}
	return document, nil
}

func (b *Backend) Put(_ context.Context, document []byte) error {
	if err := os.MkdirAll(b.folder, 0o700); err != nil {
		return err
	}
	return atomicwriter.WriteFile(filepath.Join(b.folder, documentFileName), document, 0o600)
}

func (b *Backend) Delete(context.Context) error {
	err := os.Remove(filepath.Join(b.folder, documentFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (b *Backend) Lock(_ context.Context, info records.LockInfo) (string, error) {
	lockContent, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(b.folder, 0o700); err != nil {
		return "", err
	}
	lockPath := filepath.Join(b.folder, lockFileName)
	lockFile, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	isLocked, err := flock(lockFile)
	if err != nil {
		lockFile.Close()
		return "", err
	}

	if !isLocked {
		lockFile.Close()
		// The other nemo takes the lock, and then writes its LockInfo in the
		// file. Between the two, the file is empty, and the error does not tell
		// who has the lock.
		otherLockContent, err := os.ReadFile(lockPath)
		if err != nil {
			return "", &records.LockError{}
		}
		var otherLockInfo records.LockInfo
		if err := json.Unmarshal(otherLockContent, &otherLockInfo); err != nil {
			return "", &records.LockError{}
		}
		return "", &records.LockError{Info: otherLockInfo}
	}

	if err := lockFile.Truncate(0); err != nil {
		lockFile.Close()
		return "", err
	}
	if _, err := lockFile.WriteAt(lockContent, 0); err != nil {
		lockFile.Close()
		return "", err
	}
	b.lockFile = lockFile
	b.lockID = info.ID
	return info.ID, nil
}

func (b *Backend) Unlock(_ context.Context, lockID string) error {
	if b.lockFile == nil || b.lockID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "no lock to remove: the records are in the folder %s, where a lock is released when nemo ends", b.folder)
	}
	lockFile := b.lockFile
	b.lockFile = nil
	truncateError := lockFile.Truncate(0)
	closeError := lockFile.Close()
	return errors.Join(truncateError, closeError)
}

// ListStacks returns the subfolders that have a document. An error to read one
// of them is returned: its stack would be missing from the list without a word.
func (b *Backend) ListStacks(context.Context) ([]string, error) {
	entries, err := os.ReadDir(b.folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stackNames []string
	for _, entry := range entries {
		stackFolder := filepath.Join(b.folder, entry.Name())
		// Stat also follows a link to a folder, which entry.IsDir does not.
		folderInfo, err := os.Stat(stackFolder)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !folderInfo.IsDir() {
			continue
		}

		_, err = os.Stat(filepath.Join(stackFolder, documentFileName))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		stackNames = append(stackNames, entry.Name())
	}
	return stackNames, nil
}
