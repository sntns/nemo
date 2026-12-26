package driver

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// BundlePath is the path of the bundle.json in the container of an installer,
// as CNAB defines it.
const BundlePath = "/cnab/bundle.json"

// Operation is an action of a bundle to run for an installation.
type Operation struct {
	RunReference
	Action string
	// Modifies is true if the action changes what is installed. The bundle
	// declares it for each action. RunObjectName prevents two such runs at the
	// same time for one installation.
	Modifies bool
	// PreviousRunID is the ID of the previous run, if its run object is still
	// on the target.
	PreviousRunID string
	// Deadline is the time that the installer may run, or 0 for no limit. nemo
	// stops the installer after it. If a driver can, it also gives the deadline
	// to the target, which stops the installer even if nemo is gone.
	Deadline time.Duration
	// Image is the invocation image, written name@digest. ParseBundle checks it.
	Image string
	// LoadedImage is the name that the target has for Image if nemo loaded it
	// there. It has the same digest, or it is an image ID. The driver runs it
	// and pulls nothing, because no registry may have it. It is empty if nemo
	// did not load the image, and for a driver whose installers run outside the
	// target.
	LoadedImage string
	// Bundle is the bundle.json, which the installer finds at BundlePath.
	Bundle []byte
	// Environment and Files are the inputs of the installer. BuildInputs adds the
	// bundle.json and the environment and files of Access.
	Environment map[string]string
	Files       map[string][]byte
	// Outputs has the path of each output that the action may write, by its name.
	Outputs map[string]string
	// Access is what the installer needs to reach the target. It is nil for a
	// bundle that does not deploy on the target. It may have several ways, such
	// as a socket and an address. The driver chooses one that works from the
	// place where its installers run, and returns an error if there is none.
	Access *target.Access
}

// RunObjectName returns the name of the run object. If two runs modify an
// installation after the same previous run, they have the same name, so the
// target refuses the second one.
func (operation Operation) RunObjectName() string {
	return labels.NewRunName(labels.RunDescription{
		Stack:         operation.Stack,
		Installation:  operation.Installation,
		RunID:         operation.RunID,
		Target:        operation.Target.String(),
		Action:        operation.Action,
		Modifies:      operation.Modifies,
		PreviousRunID: operation.PreviousRunID,
	})
}

// ParseBundle parses the bundle.json. It returns an error if the image of the
// operation is not the one that the bundle was built with.
func (operation Operation) ParseBundle() (cnab.ExtendedBundle, error) {
	bundle, err := cnab.UnmarshalBundle(operation.Bundle)
	if err != nil {
		return cnab.ExtendedBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "the bundle.json of the run: %w", err)
	}

	imageName, err := reference.ParseNormalizedNamed(operation.Image)
	if err != nil {
		return cnab.ExtendedBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "the invocation image %s is not pinned by digest", operation.Image)
	}
	pinnedImage, ok := imageName.(reference.Canonical)
	if !ok {
		return cnab.ExtendedBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "the invocation image %s is not pinned by digest", operation.Image)
	}
	imageDigest := pinnedImage.Digest().String()

	builtDigest := bundle.InvocationImages[0].Digest
	if builtDigest != "" && builtDigest != imageDigest {
		return cnab.ExtendedBundle{}, errdefs.Errorf(errdefs.ErrPrecondition, "the invocation image %s does not have the digest that the bundle was built with, %s", operation.Image, builtDigest)
	}

	if operation.LoadedImage != "" {
		isImageID := strings.HasPrefix(operation.LoadedImage, "sha256:")
		hasImageDigest := strings.HasSuffix(operation.LoadedImage, "@"+imageDigest)
		if !isImageID && !hasImageDigest {
			return cnab.ExtendedBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "the invocation image %s is loaded as %s, which is not pinned by digest", operation.Image, operation.LoadedImage)
		}
	}
	return bundle, nil
}

// BuildInputs returns the environment and the files of the installer. They are
// those of Access, those of the operation, and the bundle.json. The operation
// wins over Access. It returns an error if a value of the environment has more
// than maxEnvironmentValueSize bytes.
func (operation Operation) BuildInputs(maxEnvironmentValueSize int) (map[string]string, map[string][]byte, error) {
	environment := map[string]string{}
	files := map[string][]byte{}
	if operation.Access != nil {
		maps.Copy(environment, operation.Access.Environment)
		maps.Copy(files, operation.Access.Files)
	}
	maps.Copy(environment, operation.Environment)
	maps.Copy(files, operation.Files)
	files[BundlePath] = operation.Bundle

	for _, name := range slices.Sorted(maps.Keys(environment)) {
		if len(environment[name]) > maxEnvironmentValueSize {
			return nil, nil, errdefs.Errorf(errdefs.ErrUnsupported, "environment variable %s has more than %d bytes: the bundle must take this input as a file", name, maxEnvironmentValueSize)
		}
	}
	return environment, files, nil
}
