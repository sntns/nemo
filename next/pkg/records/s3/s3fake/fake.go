// Package s3fake is an S3 bucket in memory, for tests.
package s3fake

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records/s3"
)

var _ s3.Client = (*Bucket)(nil)

// Bucket is an s3.Client that keeps its objects in memory.
type Bucket struct {
	mu      sync.Mutex
	objects map[string][]byte
	// FailCall makes calls fail. If it is not nil, the bucket calls it first,
	// with the name of the call (Get, Put, Create, Delete or List) and the key, or
	// the prefix of a List. If it returns an error, the call returns this error. If
	// isApplied is also true, the bucket is changed anyway, as if only the answer
	// were lost.
	FailCall func(call, key string) (isApplied bool, err error)
}

// New returns an empty bucket.
func New() *Bucket {
	return &Bucket{objects: map[string][]byte{}}
}

func (b *Bucket) GetObject(_ context.Context, key string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.FailCall != nil {
		if _, err := b.FailCall("Get", key); err != nil {
			return nil, err
		}
	}
	object, ok := b.objects[key]
	if !ok {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no object %s", key)
	}
	return slices.Clone(object), nil
}

func (b *Bucket) PutObject(_ context.Context, key string, object []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.FailCall != nil {
		isApplied, err := b.FailCall("Put", key)
		if err != nil {
			if isApplied {
				b.objects[key] = slices.Clone(object)
			}
			return err
		}
	}
	b.objects[key] = slices.Clone(object)
	return nil
}

func (b *Bucket) CreateObject(_ context.Context, key string, object []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, alreadyExists := b.objects[key]
	if b.FailCall != nil {
		isApplied, err := b.FailCall("Create", key)
		if err != nil {
			if isApplied && !alreadyExists {
				b.objects[key] = slices.Clone(object)
			}
			return err
		}
	}
	if alreadyExists {
		return errdefs.Errorf(errdefs.ErrAlreadyExists, "an object %s is there", key)
	}
	b.objects[key] = slices.Clone(object)
	return nil
}

func (b *Bucket) DeleteObject(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.FailCall != nil {
		isApplied, err := b.FailCall("Delete", key)
		if err != nil {
			if isApplied {
				delete(b.objects, key)
			}
			return err
		}
	}
	delete(b.objects, key)
	return nil
}

func (b *Bucket) ListKeys(_ context.Context, prefix string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.FailCall != nil {
		if _, err := b.FailCall("List", prefix); err != nil {
			return nil, err
		}
	}
	var keys []string
	for _, key := range slices.Sorted(maps.Keys(b.objects)) {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}
