package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// ListStacksInLocation returns the names of the stacks whose records are in a shared
// place, given as the records of a manifest.
func (e *Engine) ListStacksInLocation(ctx context.Context, recordsLocation string) (_ []string, err error) {
	defer sanitizeError(&err)
	locationManifest := manifest.Manifest{Records: recordsLocation}
	location, err := records.ParseLocation(locationManifest.RecordsLocation())
	if err != nil {
		return nil, err
	}
	openedStore, err := e.plugins.Records.Open(location)
	if err != nil {
		return nil, err
	}
	stackLister, ok := openedStore.(records.StackLister)
	if !ok {
		return nil, errdefs.Errorf(errdefs.ErrUnsupported, "%s: listing the stacks is not supported for %s records", openedStore.Describe(), location.Scheme)
	}
	stackNames, err := stackLister.ListStacks(ctx)
	if err != nil {
		return nil, err
	}
	return sanitizeValue(stackNames), nil
}
