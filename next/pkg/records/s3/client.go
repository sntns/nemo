package s3

import (
	"context"
	"errors"
)

// ErrRefused is the error of a call that S3 refused. The SDK sends a request again when its
// answer is lost: S3 may have done the first one and refused the second one.
var ErrRefused = errors.New("refused")

// Client is what this store needs from S3, on one bucket.
type Client interface {
	// GetObject returns errdefs.ErrNotFound if the object does not exist, and
	// another error if the bucket does not.
	GetObject(ctx context.Context, key string) ([]byte, error)
	// PutObject writes an object, and replaces it if it exists.
	PutObject(ctx context.Context, key string, object []byte) error
	// CreateObject writes an object that does not exist (If-None-Match: *). If it
	// exists, or if another client is writing it, the error is
	// errdefs.ErrAlreadyExists.
	CreateObject(ctx context.Context, key string, object []byte) error
	// DeleteObject removes an object. It does nothing if the object does not
	// exist.
	DeleteObject(ctx context.Context, key string) error
	// ListKeys returns the keys of all the objects that start with a prefix.
	ListKeys(ctx context.Context, prefix string) ([]string, error)
}
