package load_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

const (
	pulledImage = "mirror.example.com/shop/api@sha256:11"
	loadedImage = "registry.example.com/shop/api@sha256:11"
)

func newRecordedAPI(digest string) *records.Installation {
	return &records.Installation{
		LastAppliedRun: records.Run{Action: "install", Status: records.Succeeded},
		Bundle: records.BundleRef{
			Address: apiAddress,
			Digest:  digest,
			Images:  map[string]string{apiImage: pulledImage},
		},
	}
}

// The registry does not answer: nemo uses the bundle that the records have for the same
// address, and says so. Anything else is the error of the registry.
func TestLoadManifestBundlesWithoutRegistry(t *testing.T) {
	bundles := map[string]json.RawMessage{
		"sha256:aa": []byte(apiBundleJSON),
		"sha256:bb": []byte(apiBundleJSON),
	}
	tests := []struct {
		name           string
		bundle         manifest.BundleRef
		registryError  error
		stackRecords   *records.StackRecords
		expectedDigest string
	}{
		{
			name:          "the bundle of the records",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
			},
			expectedDigest: "sha256:aa",
		},
		{
			name:          "the bundle of a run that did not end",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{
					"api": {
						Bundle:     records.BundleRef{Address: "docker://registry.example.com/shop/api:1.3.0", Digest: "sha256:aa"},
						PendingRun: &records.PendingRun{Bundle: newRecordedAPI("sha256:bb").Bundle},
					},
				},
			},
			expectedDigest: "sha256:bb",
		},
		{
			name:          "the bundle of a run that did not end, after the tag moved",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{
					"api": {
						LastAppliedRun: records.Run{Action: "install", Status: records.Succeeded},
						Bundle:         newRecordedAPI("sha256:aa").Bundle,
						PendingRun:     &records.PendingRun{Bundle: newRecordedAPI("sha256:bb").Bundle},
					},
				},
			},
			expectedDigest: "sha256:bb",
		},
		{
			name:          "another bundle that was uninstalled from another target",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
				OtherTargets: map[string]*records.TargetRecords{
					"swarm k2x9": {
						Installations: map[string]*records.Installation{
							"api": {
								LastAppliedRun: records.Run{Action: "uninstall", Status: records.Succeeded},
								Bundle:         newRecordedAPI("sha256:bb").Bundle,
							},
						},
					},
				},
			},
			expectedDigest: "sha256:aa",
		},
		{
			name:          "the same bundle on two targets",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
				OtherTargets: map[string]*records.TargetRecords{
					"swarm k2x9": {Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")}},
				},
			},
			expectedDigest: "sha256:aa",
		},
		{
			name:          "two bundles on two targets",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
				OtherTargets: map[string]*records.TargetRecords{
					"swarm k2x9": {Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:bb")}},
				},
			},
		},
		{
			name:          "two bundles on two targets, and a digest in the manifest",
			bundle:        manifest.BundleRef{Version: "1.4.0", Digest: "sha256:bb"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
				OtherTargets: map[string]*records.TargetRecords{
					"swarm k2x9": {Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:bb")}},
				},
			},
			expectedDigest: "sha256:bb",
		},
		{
			name:          "another version",
			bundle:        manifest.BundleRef{Version: "1.5.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
			},
		},
		{
			name:          "another digest",
			bundle:        manifest.BundleRef{Version: "1.4.0", Digest: "sha256:cc"},
			registryError: errdefs.ErrUnavailable,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
			},
		},
		{
			name:          "a new installation",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
			stackRecords:  &records.StackRecords{},
		},
		{
			name:          "no records",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrUnavailable,
		},
		{
			name:          "a registry that answers",
			bundle:        manifest.BundleRef{Version: "1.4.0"},
			registryError: errdefs.ErrPrecondition,
			stackRecords: &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.stackRecords != nil {
				test.stackRecords.Bundles = bundles
			}
			loader := newLoader(&fakeRegistry{err: test.registryError}, manifest.Installation{Name: "api", Bundle: test.bundle})

			manifestBundles := loader.LoadManifestBundles(t.Context(), test.stackRecords, nil)

			if test.expectedDigest == "" {
				if !errors.Is(manifestBundles.Problems, test.registryError) || len(manifestBundles.Warnings) > 0 {
					t.Errorf("expected the error of the registry, got %v and %v", manifestBundles.Problems, manifestBundles.Warnings)
				}
				return
			}
			if len(manifestBundles.Problems) > 0 {
				t.Fatal(manifestBundles.Problems)
			}
			if digest := manifestBundles.Bundles["api"].Digest; digest != test.expectedDigest {
				t.Errorf("expected the digest %s, got %s", test.expectedDigest, digest)
			}
			if warnings := manifestBundles.Warnings.Error(); !strings.Contains(warnings, "shop: the registry does not answer: the bundles of the records are used for api") {
				t.Errorf("expected a warning, got %q", warnings)
			}
		})
	}
}

// The user stops the command: nothing else is tried.
func TestLoadBundleCanceled(t *testing.T) {
	installation := manifest.Installation{Name: "api", Bundle: manifest.BundleRef{Version: "1.4.0"}}
	loader := newLoader(&fakeRegistry{err: errdefs.ErrUnavailable}, installation)
	stackRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{"api": newRecordedAPI("sha256:aa")},
		Bundles:       map[string]json.RawMessage{"sha256:aa": []byte(apiBundleJSON)},
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := loader.LoadBundle(ctx, stackRecords, installation); !errors.Is(err, errdefs.ErrUnavailable) {
		t.Errorf("expected the error of the registry, got %v", err)
	}
}

// The images of a recorded bundle are those of a pull, even if target.images changed since
// the last run.
func TestLoadBundleWithoutRegistryAfterAnotherImagesSetting(t *testing.T) {
	recordedImages := map[string]records.BundleRef{
		"pulled": {
			Images: map[string]string{apiImage: pulledImage},
		},
		"loaded": {
			Images:       map[string]string{apiImage: loadedImage},
			ImageSources: map[string]string{loadedImage: pulledImage},
		},
	}
	for recordedName, recordedBundle := range recordedImages {
		for _, imagesSetting := range []string{"", target.ImagesLoad} {
			t.Run(recordedName+fmt.Sprintf(" then %q", imagesSetting), func(t *testing.T) {
				installation := manifest.Installation{Name: "api", Bundle: manifest.BundleRef{Version: "1.4.0"}}
				registry := &fakeRegistry{digest: "sha256:aa", images: map[string]string{apiImage: pulledImage}}
				loader := newLoader(registry, installation)
				loader.Manifest.Target.Images = imagesSetting
				pulledBundle, err := loader.LoadBundle(t.Context(), nil, installation)
				if err != nil {
					t.Fatal(err)
				}

				registry.err = errdefs.ErrUnavailable
				recordedBundle.Address = apiAddress
				recordedBundle.Digest = "sha256:aa"
				stackRecords := &records.StackRecords{
					Installations: map[string]*records.Installation{
						"api": {
							LastAppliedRun: records.Run{Action: "install", Status: records.Succeeded},
							Bundle:         recordedBundle,
						},
					},
					Bundles: map[string]json.RawMessage{"sha256:aa": []byte(apiBundleJSON)},
				}
				recoveredBundle, err := loader.LoadBundle(t.Context(), stackRecords, installation)
				if err != nil {
					t.Fatal(err)
				}

				if !maps.Equal(recoveredBundle.Images, pulledBundle.Images) {
					t.Errorf("expected the images %v, got %v", pulledBundle.Images, recoveredBundle.Images)
				}
				if !maps.Equal(recoveredBundle.ImageSources, pulledBundle.ImageSources) {
					t.Errorf("expected the image sources %v, got %v", pulledBundle.ImageSources, recoveredBundle.ImageSources)
				}
			})
		}
	}
}
