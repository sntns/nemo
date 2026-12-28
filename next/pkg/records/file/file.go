// Package file saves the records in a folder. The folder has the document and a lock
// file, which nemo locks with flock, or with LockFileEx on Windows. The lock ends when
// its process ends. On some network file systems, the other machines do not see this
// lock. A folder on such a file system must be used by one machine at a time.
//
// Only the owner of the document can read it. On Windows, it has the permissions of the
// folder where it is.
package file

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// Scheme is the scheme of the locations of this store.
const Scheme = "file"

const (
	documentFileName = "stack.json"
	lockFileName     = "stack.json.lock"
)

var (
	_ records.Store       = (*Store)(nil)
	_ records.StackLister = (*Store)(nil)
)

// Store is the records.Store of a folder.
type Store struct {
	folder string
	// lockFile is open while this Store holds the lock.
	lockFile *os.File
	lockID   string
}

// Open returns the store of a folder.
func Open(location records.Location) (records.Store, error) {
	return New(location.Path), nil
}

// New returns the store of a folder.
func New(folder string) *Store {
	return &Store{folder: folder}
}

func (s *Store) Describe() string {
	return s.folder
}

func (s *Store) Get(context.Context) ([]byte, error) {
	document, err := os.ReadFile(filepath.Join(s.folder, documentFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no records in %s", s.folder)
	}
	if err != nil {
		return nil, err
	}
	return document, nil
}

func (s *Store) Put(_ context.Context, document []byte) error {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	return replaceFile(filepath.Join(s.folder, documentFileName), document)
}

func (s *Store) Delete(context.Context) error {
	err := os.Remove(filepath.Join(s.folder, documentFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) Lock(_ context.Context, info records.LockInfo) (string, error) {
	lockContent, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return "", err
	}
	lockPath := filepath.Join(s.folder, lockFileName)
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
	s.lockFile = lockFile
	s.lockID = info.ID
	return info.ID, nil
}

func (s *Store) Unlock(_ context.Context, lockID string) error {
	if s.lockFile == nil || s.lockID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "no lock to remove: the records are in the folder %s, where a lock is released when nemo ends", s.folder)
	}
	lockFile := s.lockFile
	s.lockFile = nil
	truncateError := lockFile.Truncate(0)
	unlockError := funlock(lockFile)
	closeError := lockFile.Close()
	return errors.Join(truncateError, unlockError, closeError)
}

// ListStacks returns the subfolders that have a document. An error to read one
// of them is returned: its stack would be missing from the list without a word.
func (s *Store) ListStacks(context.Context) ([]string, error) {
	entries, err := os.ReadDir(s.folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stackNames []string
	for _, entry := range entries {
		stackFolder := filepath.Join(s.folder, entry.Name())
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
