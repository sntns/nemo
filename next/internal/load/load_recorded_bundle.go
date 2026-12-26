package load

import (
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// LoadRecordedBundle reads from the records the bundle of a run.
func LoadRecordedBundle(stackRecords *records.StackRecords, recordedBundle records.BundleRef) (Bundle, error) {
	bundleJSON, isRecorded := stackRecords.Bundles[recordedBundle.Digest]
	if !isRecorded {
		return Bundle{}, errdefs.Errorf(errdefs.ErrIntegrity, "the records do not contain the bundle.json with the digest %s", recordedBundle.Digest)
	}
	bundle, err := DecodeBundle(recordedBundle.Address, recordedBundle.Repository, recordedBundle.Digest, bundleJSON)
	if err != nil {
		return Bundle{}, err
	}
	bundle.Images = recordedBundle.Images
	bundle.ImageSources = recordedBundle.ImageSources
	return bundle, nil
}
