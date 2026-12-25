// Package s3 saves the records in a bucket, like the s3 backend of Terraform with
// use_lockfile: one object for the document and one for the lock. nemo has no
// implementation of Client yet, so Open always returns an error. Only the tests
// use the backend, with New.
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

// Scheme is the scheme of the locations of this backend.
const Scheme = "s3"

const (
	documentName = "stack.json"
	lockName     = "stack.json.lock"
)

var _ records.Backend = (*Backend)(nil)

// Backend is the records.Backend of a bucket.
type Backend struct {
	client Client
	bucket string
	prefix string
}

// Open checks the location, then returns an error, because nemo has no Client
// yet.
func Open(location records.Location) (records.Backend, error) {
	if _, err := ParseConfig(location); err != nil {
		return nil, err
	}
	return nil, errdefs.Errorf(errdefs.ErrNotImplemented, "not supported yet")
}

// New returns the backend that uses this client.
func New(client Client, bucket, prefix string) *Backend {
	return &Backend{
		client: client,
		bucket: bucket,
		prefix: prefix,
	}
}

func (b *Backend) Describe() string {
	return "s3://" + path.Join(b.bucket, b.prefix)
}

func (b *Backend) Get(ctx context.Context) ([]byte, error) {
	return b.client.GetObject(ctx, path.Join(b.prefix, documentName))
}

func (b *Backend) Put(ctx context.Context, document []byte) error {
	return b.client.PutObject(ctx, path.Join(b.prefix, documentName), document)
}

func (b *Backend) Delete(ctx context.Context) error {
	return b.client.DeleteObject(ctx, path.Join(b.prefix, documentName))
}

func (b *Backend) Lock(ctx context.Context, info records.LockInfo) (string, error) {
	lockContent, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	createError := b.client.CreateObject(ctx, path.Join(b.prefix, lockName), lockContent)
	if createError == nil {
		return info.ID, nil
	}

	// The bucket may have created the object although its answer was lost. So read
	// the lock, even if the command was interrupted.
	currentLockInfo, readError := b.readLockInfo(context.WithoutCancel(ctx))
	if readError == nil && currentLockInfo.ID == info.ID {
		return info.ID, nil
	}
	if readError == nil {
		return "", &records.LockError{Info: currentLockInfo, OutlivesProcess: true}
	}
	if !errdefs.IsNotFound(readError) {
		return "", fmt.Errorf("locking %s: %w. The lock cannot be read either: %w. If the stack stays locked, remove the lock with: nemo stack unlock STACK %s", b.Describe(), createError, readError, info.ID)
	}
	if errors.Is(createError, errdefs.ErrAlreadyExists) {
		// The other nemo has unlocked the records since then. The caller can try
		// again.
		return "", &records.LockError{}
	}
	return "", fmt.Errorf("locking %s: %w", b.Describe(), createError)
}

func (b *Backend) Unlock(ctx context.Context, lockID string) error {
	currentLockInfo, err := b.readLockInfo(ctx)
	if errdefs.IsNotFound(err) {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s is not locked", b.Describe())
	}
	if err != nil {
		return err
	}
	if currentLockInfo.ID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "the ID of the lock of %s is %s, not %s", b.Describe(), currentLockInfo.ID, lockID)
	}
	return b.client.DeleteObject(ctx, path.Join(b.prefix, lockName))
}

// readLockInfo reads the lock. The error is errdefs.ErrNotFound if there is no
// lock.
func (b *Backend) readLockInfo(ctx context.Context) (records.LockInfo, error) {
	lockContent, err := b.client.GetObject(ctx, path.Join(b.prefix, lockName))
	if err != nil {
		return records.LockInfo{}, err
	}
	var lockInfo records.LockInfo
	if err := json.Unmarshal(lockContent, &lockInfo); err != nil {
		return records.LockInfo{}, errdefs.Errorf(errdefs.ErrIntegrity, "%s in %s: %w", lockName, b.Describe(), err)
	}
	return lockInfo, nil
}
