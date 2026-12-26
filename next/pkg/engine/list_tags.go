package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// ListTags returns the tags of a repository, in the order that it gives them.
func (e *Engine) ListTags(ctx context.Context, repository string) (_ []string, err error) {
	defer sanitizeError(&err)
	tagLister, ok := e.bundleSource.(bundle.TagLister)
	if !ok {
		return nil, errdefs.Errorf(errdefs.ErrUnsupported, "%s: this version of nemo cannot list the tags of a repository", repository)
	}
	return tagLister.ListTags(ctx, repository)
}
