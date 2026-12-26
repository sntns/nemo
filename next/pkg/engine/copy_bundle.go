package engine

import (
	"context"
	"strings"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// CopyOptions are the options of CopyBundle.
type CopyOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events event.Sink
}

// CopyBundle copies a bundle and its images without changing them. It returns the new
// address of the bundle, with its tag and its digest.
func (e *Engine) CopyBundle(ctx context.Context, sourceAddress, destinationAddress string, options CopyOptions) (_ string, err error) {
	defer sanitizeError(&err)
	bundleWriter, ok := e.bundleSource.(bundle.Writer)
	if !ok {
		return "", errdefs.Errorf(errdefs.ErrUnsupported, "this version of nemo cannot write bundles")
	}

	copyStep := event.Event{
		Action:   event.ActionCopy,
		Resource: "bundle:" + strings.TrimPrefix(sourceAddress, "docker://"),
	}
	var copiedAddress string
	err = event.RunStep(e.newBus(options.Events, "", "copy"), copyStep, func() error {
		address, err := bundleWriter.Copy(ctx, sourceAddress, destinationAddress)
		copiedAddress = address
		return err
	})
	if err != nil {
		return "", err
	}
	return sanitizeValue(copiedAddress), nil
}
