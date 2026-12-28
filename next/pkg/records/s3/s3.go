// Package s3 saves the records in a bucket, like the s3 backend of Terraform with
// use_lockfile: one object for the document and one for the lock. nemo has no
// implementation of Client yet, so Open always returns an error. Only the tests
// use the store, with New.
//
// The location is s3://bucket/prefix, with the optional settings of ParseConfig:
// s3://bucket/prefix?region=eu-west-3. It never has the credentials.
package s3

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// Scheme is the scheme of the locations of this store.
const Scheme = "s3"

const (
	documentName = "stack.json"
	lockName     = "stack.json.lock"
)

var _ records.Store = (*Store)(nil)

// Store is the records.Store of a bucket.
type Store struct {
	client Client
	bucket string
	prefix string
}

// Open checks the location, then returns an error, because nemo has no Client
// yet.
func Open(location records.Location) (records.Store, error) {
	if _, err := ParseConfig(location); err != nil {
		return nil, err
	}
	return nil, errdefs.Errorf(errdefs.ErrNotImplemented, "not supported yet")
}

// New returns the store that uses this client.
func New(client Client, bucket, prefix string) *Store {
	return &Store{
		client: client,
		bucket: bucket,
		prefix: prefix,
	}
}

func (s *Store) Describe() string {
	return "s3://" + path.Join(s.bucket, s.prefix)
}

func (s *Store) Get(ctx context.Context) ([]byte, error) {
	return s.client.GetObject(ctx, path.Join(s.prefix, documentName))
}

func (s *Store) Put(ctx context.Context, document []byte) error {
	return s.client.PutObject(ctx, path.Join(s.prefix, documentName), document)
}

func (s *Store) Delete(ctx context.Context) error {
	return s.client.DeleteObject(ctx, path.Join(s.prefix, documentName))
}

func (s *Store) Lock(ctx context.Context, info records.LockInfo) (string, error) {
	lockContent, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	createError := s.client.CreateObject(ctx, path.Join(s.prefix, lockName), lockContent)
	if createError == nil {
		return info.ID, nil
	}

	// The bucket may have created the object although its answer was lost. So read
	// the lock, even if the command was interrupted.
	currentLockInfo, readError := s.readLockInfo(context.WithoutCancel(ctx))
	if readError == nil && currentLockInfo.ID == info.ID {
		return info.ID, nil
	}
	if readError == nil {
		return "", &records.LockError{Info: currentLockInfo, OutlivesProcess: true}
	}
	if !errdefs.IsNotFound(readError) {
		return "", fmt.Errorf("locking %s: %w. The lock cannot be read either: %w. If the stack stays locked, remove the lock with: nemo stack unlock STACK %s", s.Describe(), createError, readError, info.ID)
	}
	if errors.Is(createError, errdefs.ErrAlreadyExists) {
		// The other nemo has unlocked the records since then. The caller can try
		// again.
		return "", &records.LockError{}
	}
	return "", fmt.Errorf("locking %s: %w", s.Describe(), createError)
}

func (s *Store) Unlock(ctx context.Context, lockID string) error {
	currentLockInfo, err := s.readLockInfo(ctx)
	if errdefs.IsNotFound(err) {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s is not locked", s.Describe())
	}
	if err != nil {
		return err
	}
	if currentLockInfo.ID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "the ID of the lock of %s is %s, not %s", s.Describe(), currentLockInfo.ID, lockID)
	}
	return s.client.DeleteObject(ctx, path.Join(s.prefix, lockName))
}

// readLockInfo reads the lock. The error is errdefs.ErrNotFound if there is no
// lock.
func (s *Store) readLockInfo(ctx context.Context) (records.LockInfo, error) {
	lockContent, err := s.client.GetObject(ctx, path.Join(s.prefix, lockName))
	if err != nil {
		return records.LockInfo{}, err
	}
	var lockInfo records.LockInfo
	if err := json.Unmarshal(lockContent, &lockInfo); err != nil {
		return records.LockInfo{}, errdefs.Errorf(errdefs.ErrIntegrity, "%s in %s: %w", lockName, s.Describe(), err)
	}
	return lockInfo, nil
}
