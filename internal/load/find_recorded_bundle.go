package load

import (
	"cmp"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/records"
)

// findRecordedBundle returns the bundle of an installation that is installed, or that a run
// was installing, as the registry gave it at this address. If digest is not empty, the bundle
// has this digest. The target is not known yet, so it returns false if the bundles of two
// targets differ.
func findRecordedBundle(stackRecords *records.StackRecords, installationName, address, digest string) (bundle.PulledBundle, bool) {
	if stackRecords == nil {
		return bundle.PulledBundle{}, false
	}
	recordedInstallations := []*records.Installation{stackRecords.Installations[installationName]}
	for _, otherTarget := range stackRecords.OtherTargets {
		recordedInstallations = append(recordedInstallations, otherTarget.Installations[installationName])
	}

	var foundBundle records.BundleRef
	for _, recordedInstallation := range recordedInstallations {
		if recordedInstallation == nil {
			continue
		}
		var recordedBundle records.BundleRef
		if recordedInstallation.IsPresent() {
			recordedBundle = recordedInstallation.Bundle
		}
		// The bundle of a run that did not end is the last one that was pulled.
		pendingRun := recordedInstallation.PendingRun
		if pendingRun != nil && pendingRun.Bundle.Address == address {
			recordedBundle = pendingRun.Bundle
		}
		if recordedBundle.Address != address || (digest != "" && recordedBundle.Digest != digest) {
			continue
		}
		if foundBundle.Digest != "" && foundBundle.Digest != recordedBundle.Digest {
			return bundle.PulledBundle{}, false
		}
		foundBundle = recordedBundle
	}
	bundleJSON, isRecorded := stackRecords.Bundles[foundBundle.Digest]
	if !isRecorded {
		return bundle.PulledBundle{}, false
	}

	// An image that nemo loaded is recorded under the name that the target gives it, and its
	// source is the address that the registry gave.
	imageAddresses := map[string]string{}
	for bundleImageName, imageAddress := range foundBundle.Images {
		imageAddresses[bundleImageName] = cmp.Or(foundBundle.ImageSources[imageAddress], imageAddress)
	}
	return bundle.PulledBundle{
		Address: address,
		Digest:  foundBundle.Digest,
		JSON:    bundleJSON,
		Images:  imageAddresses,
	}, true
}
