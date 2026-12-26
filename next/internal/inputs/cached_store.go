package inputs

import (
	"sync"

	"github.com/cnabio/cnab-go/secrets"

	"github.com/sntns/nemo/next/pkg/manifest"
)

type cachedStore struct {
	store  secrets.Store
	mutex  sync.Mutex
	values map[manifest.Source]string
}

// NewCachedStore returns a store that reads each source once. A command resolves its
// inputs to plan, then again when each installer starts: a file, or what a command
// prints, may have changed in between.
func NewCachedStore(store secrets.Store) secrets.Store {
	return &cachedStore{
		store:  store,
		values: map[manifest.Source]string{},
	}
}

// Resolve holds the lock while it reads: two installers that start together read a
// one-time token once.
func (c *cachedStore) Resolve(key, value string) (string, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	source := manifest.Source{Key: key, Value: value}
	cachedValue, isCached := c.values[source]
	if isCached {
		return cachedValue, nil
	}
	resolvedValue, err := c.store.Resolve(key, value)
	if err != nil {
		return resolvedValue, err
	}
	c.values[source] = resolvedValue
	return resolvedValue, nil
}
