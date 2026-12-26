package enginetest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/distribution/reference"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

var (
	_ bundle.Source    = (*Registry)(nil)
	_ bundle.TagLister = (*Registry)(nil)
)

// Registry is a registry of bundles in memory. As in a real one, a tag may move to
// another bundle, and a digest always gives the same bundle.
type Registry struct {
	mutex           sync.Mutex
	bundlesByTag    map[string]bundle.PulledBundle
	bundlesByDigest map[string]bundle.PulledBundle
}

// Push adds a bundle.json at an address, with its digest.
func (r *Registry) Push(address, digest string, bundleJSON []byte) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.bundlesByTag == nil {
		r.bundlesByTag = map[string]bundle.PulledBundle{}
		r.bundlesByDigest = map[string]bundle.PulledBundle{}
	}
	pushedBundle := bundle.PulledBundle{
		Address: address,
		Digest:  digest,
		JSON:    bundleJSON,
	}
	r.bundlesByTag[address] = pushedBundle
	r.bundlesByDigest[getRepository(address)+"@"+digest] = pushedBundle
}

// Untag removes a tag. The digest can still be pulled.
func (r *Registry) Untag(address string) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	delete(r.bundlesByTag, address)
}

// Pull implements bundle.Source.
func (r *Registry) Pull(_ context.Context, address, digest string) (bundle.PulledBundle, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if digest != "" {
		pulledBundle, exists := r.bundlesByDigest[getRepository(address)+"@"+digest]
		if !exists {
			return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrNotFound, "%s@%s", getRepository(address), digest)
		}
		return pulledBundle, nil
	}
	pulledBundle, exists := r.bundlesByTag[address]
	if !exists {
		return bundle.PulledBundle{}, fmt.Errorf("%s: %w", address, errdefs.ErrNotFound)
	}
	return pulledBundle, nil
}

// ListTags implements bundle.TagLister. The tags are sorted.
func (r *Registry) ListTags(_ context.Context, repository string) ([]string, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	var tags []string
	for address := range r.bundlesByTag {
		parsedAddress, err := manifest.ParseAddress(address)
		if err != nil {
			continue
		}
		taggedReference, hasTag := parsedAddress.Reference.(reference.Tagged)
		if hasTag && parsedAddress.Repository() == getRepository(repository) {
			tags = append(tags, taggedReference.Tag())
		}
	}
	if len(tags) == 0 {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no repository %s", repository)
	}
	slices.Sort(tags)
	return tags, nil
}

// getRepository returns the repository of an address, without its tag.
func getRepository(address string) string {
	parsedAddress, err := manifest.ParseAddress(address)
	if err != nil {
		return address
	}
	return parsedAddress.Repository()
}
