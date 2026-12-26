package engine

import (
	"context"
	"strings"

	"github.com/sntns/nemo/next/internal/build"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// BuildOptions has what a bundle is built from, and where it is pushed.
type BuildOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events event.Sink
	// Files are compose files, merged in their order. One of them has
	// x-nemo-bundle.
	Files []string
	// Version is used instead of the version of x-nemo-bundle.
	Version string
	// Images are the addresses of the images, by the name that a service gives
	// each.
	Images map[string]string
	// InstallerImage is the address of gill.
	InstallerImage string
	// Destination is where the bundle is pushed, with its images: a repository, or
	// an OCI layout. If it is empty, BuiltBundle has the bundle.json, and the images
	// stay where they are.
	Destination string
}

// BuiltBundle is a bundle that was built.
type BuiltBundle struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Address is where the bundle was pushed, with its tag and its digest. It is empty
	// if the bundle was not pushed.
	Address string `json:"address,omitempty"`
	JSON    []byte `json:"-"`
}

// BuildBundle builds a bundle from compose files.
func (e *Engine) BuildBundle(ctx context.Context, options BuildOptions) (_ *BuiltBundle, err error) {
	defer sanitizeError(&err)
	bundleWriter, ok := e.bundleSource.(bundle.Writer)
	if !ok {
		return nil, errdefs.Errorf(errdefs.ErrUnsupported, "this version of nemo cannot write bundles")
	}

	buildRequest := build.Request{
		Files:          options.Files,
		Version:        options.Version,
		Images:         options.Images,
		InstallerImage: options.InstallerImage,
	}
	buildResult, err := build.Build(ctx, buildRequest, bundleWriter.ResolveImage)
	if err != nil {
		return nil, err
	}
	builtBundle := &BuiltBundle{
		Name:    buildResult.Name,
		Version: buildResult.Version,
		JSON:    buildResult.JSON,
	}
	if options.Destination == "" {
		return builtBundle, nil
	}

	pushStep := event.Event{
		Action:   event.ActionPush,
		Resource: "bundle:" + strings.TrimPrefix(options.Destination, "docker://"),
	}
	err = event.RunStep(e.newBus(options.Events, "", "build"), pushStep, func() error {
		pushedAddress, err := bundleWriter.Push(ctx, buildResult.JSON, buildResult.Images, options.Destination)
		builtBundle.Address = pushedAddress
		return err
	})
	if err != nil {
		return nil, err
	}
	return builtBundle, nil
}
