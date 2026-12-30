package load

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/distribution/reference"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// LoadBundle reads the bundle of an installation, where the manifest says it is. If its
// registry does not answer, it returns the one that the records have for this address, with
// the RegistryError. stackRecords can be nil.
func (l BundleLoader) LoadBundle(ctx context.Context, stackRecords *records.StackRecords, installation manifest.Installation) (Bundle, error) {
	address, err := l.Manifest.BundleAddress(installation)
	if err != nil {
		return Bundle{}, err
	}
	digest := cmp.Or(installation.Bundle.Digest, l.Digests[installation.Name])

	var pulledBundle bundle.PulledBundle
	var registryError error
	pullEvent := event.Event{
		Action:   event.ActionRead,
		Resource: "bundle:" + strings.TrimPrefix(address, "docker://"),
	}
	err = event.RunStep(l.Events, pullEvent, func() error {
		var err error
		pulledBundle, err = l.Source.Pull(ctx, address, digest)
		if !errors.Is(err, errdefs.ErrUnavailable) || ctx.Err() != nil {
			return err
		}
		recordedBundle, isRecorded := findRecordedBundle(stackRecords, installation.Name, address, digest)
		if !isRecorded {
			return err
		}
		pulledBundle = recordedBundle
		registryError = err
		return nil
	})
	if err != nil {
		return Bundle{}, err
	}
	if digest != "" && pulledBundle.Digest != digest {
		return Bundle{}, errdefs.Errorf(errdefs.ErrIntegrity, "%s returned the digest %s instead of %s", address, pulledBundle.Digest, digest)
	}

	parsedAddress, err := manifest.ParseAddress(address)
	if err != nil {
		return Bundle{}, err
	}
	loadedBundle, err := DecodeBundle(address, parsedAddress.Repository(), pulledBundle.Digest, pulledBundle.JSON)
	if err != nil {
		return Bundle{}, err
	}
	if err := loadedBundle.Document.CheckRequiredExtensions(); err != nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrUnsupported, "%s: %w", address, err)
	}
	// Porter's tags are v and the version.
	version := strings.TrimPrefix(installation.Bundle.Version, "v")
	if version != "" && version != strings.TrimPrefix(loadedBundle.Version, "v") {
		return Bundle{}, errdefs.Errorf(errdefs.ErrConflict, "%s has version %s, but version %s is required", address, loadedBundle.Version, installation.Bundle.Version)
	}

	loadedBundle.RegistryError = registryError
	loadedBundle.Images = pulledBundle.Images
	if l.Manifest.Target.Images != target.ImagesLoad {
		return loadedBundle, nil
	}
	if l.InstallersRunOutsideTarget && !loadedBundle.MustAccessTarget() {
		return loadedBundle, nil
	}

	// nemo loads on the target the images that the bundle deploys there and, if it
	// runs there, its installer. The target has each under the name that the bundle
	// gives it, wherever the bundle was copied: an installer that several bundles
	// share is loaded once.
	loadedBundle.Images = map[string]string{}
	loadedBundle.ImageSources = map[string]string{}
	for bundleImageName, imageAddress := range pulledBundle.Images {
		loadedBundle.Images[bundleImageName] = imageAddress
		isInstaller := bundleImageName == loadedBundle.InstallerImageName()
		if isInstaller && l.InstallersRunOutsideTarget {
			continue
		}
		if !isInstaller && !loadedBundle.MustAccessTarget() {
			continue
		}

		_, imageDigest, hasDigest := strings.Cut(imageAddress, "@")
		if !hasDigest {
			return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: image %s has no digest in the bundle, and nemo can only load images with a digest", address, bundleImageName)
		}
		imageReference, err := reference.ParseNormalizedNamed(bundleImageName)
		if err != nil {
			// The target cannot have an image under this name: it has it under its address.
			loadedBundle.ImageSources[imageAddress] = imageAddress
			continue
		}
		targetImageName := reference.FamiliarName(imageReference) + "@" + imageDigest
		loadedBundle.Images[bundleImageName] = targetImageName
		loadedBundle.ImageSources[targetImageName] = imageAddress
	}
	return loadedBundle, nil
}
