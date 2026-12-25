package oci

import (
	"context"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// ListTags returns the tags of a repository, or of a layout.
func (s *Source) ListTags(ctx context.Context, repository string) ([]string, error) {
	parsedAddress, err := parseBundleAddress(repository)
	if err != nil {
		return nil, err
	}

	if !parsedAddress.isInRegistry() {
		tags, err := newLayoutFolder(ctx, parsedAddress.Path).listTags()
		if err != nil {
			return nil, describeError(err, parsedAddress)
		}
		return tags, nil
	}

	repositoryName, err := name.NewRepository(parsedAddress.Reference.Name())
	if err != nil {
		return nil, describeError(err, parsedAddress)
	}
	tags, err := remote.List(repositoryName, s.remoteOptions(ctx)...)
	if err != nil {
		return nil, describeError(err, parsedAddress)
	}
	return tags, nil
}
