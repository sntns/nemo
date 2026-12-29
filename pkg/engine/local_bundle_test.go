package engine

// Bundles in a layout on the disk of the caller. The records have the bundle that they
// name: the layout may be built again, or removed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/memory"
)

// writeLocalBundle puts a bundle in a layout on the disk of the caller, and returns its
// address.
func (w *fakeWorld) writeLocalBundle(t *testing.T, path, name string) string {
	t.Helper()
	installerImage := "registry.example.com/local/" + name + ":1"
	data, err := json.Marshal(map[string]any{
		"schemaVersion": "1.2.0",
		"name":          name,
		"version":       "1.0.0",
		"description":   fmt.Sprintf("build %d", w.buildCount),
		"invocationImages": []any{
			map[string]any{
				"imageType": "docker",
				"image":     installerImage,
			},
		},
		"custom": map[string]any{
			"io.nemo.contract": 2,
			"io.nemo.compose":  newComposeExtension(name),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	address := "oci:" + absolutePath
	loadedBundle, err := load.DecodeBundle(address, address, computeDigest(data), data)
	if err != nil {
		t.Fatal(err)
	}
	w.bundles.bundles[address] = loadedBundle
	w.bundles.digests[address+"@"+loadedBundle.Digest] = bundle.PulledBundle{
		Address: address,
		Digest:  loadedBundle.Digest,
		JSON:    data,
	}
	w.driver.RegisterProgram(installerImage, succeedInstaller)
	return address
}

// newShopManifestWithAddon returns the shop with a bundle of the disk of the caller.
func newShopManifestWithAddon(t *testing.T, address string) *manifest.Manifest {
	t.Helper()
	shopWithAddon := decodeManifest(t, shopManifest)
	shopWithAddon.Installations = append(shopWithAddon.Installations, manifest.Installation{
		Name:   "addon",
		Bundle: manifest.BundleRef{File: address},
	})
	return shopWithAddon
}

// The writer of an add-on installs it in a stack that runs from a file, which does not
// list it.
func TestUninstallAddon(t *testing.T) {
	for name, uninstallAddon := range map[string]func(engine *Engine, stack Stack) error{
		"by the next up of the file": func(engine *Engine, stack Stack) error {
			_, err := engine.Up(t.Context(), stack, UpOptions{})
			return err
		},
		"by a down that names it": func(engine *Engine, stack Stack) error {
			_, err := engine.Down(t.Context(), stack, DownOptions{Installations: []string{"addon"}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Given a stack, where an add-on is installed twice: it was uninstalled between
			world := newFakeWorld(t)
			address := world.writeLocalBundle(t, filepath.Join(t.TempDir(), "addon.oci"), "addon")
			stack := Stack{Manifest: decodeManifest(t, shopManifest)}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			stackWithAddon := Stack{Manifest: newShopManifestWithAddon(t, address)}
			for range 2 {
				if _, err := world.engine.Up(t.Context(), stackWithAddon, UpOptions{Installations: []string{"addon"}}); err != nil {
					t.Fatal(err)
				}

				// When it is uninstalled
				if err := uninstallAddon(world.engine, stack); err != nil {
					t.Fatal(err)
				}

				// Then its bundle ran last
				actions := world.listActions()
				if lastAction := actions[len(actions)-1]; lastAction != "uninstall addon" {
					t.Errorf("expected the add-on uninstalled, got %v", actions)
				}
			}
		})
	}
}

// A clean of the build, or of the worktree, removes the layout before the add-on is
// dropped: its bundle is in the records alone. Without it, every up would stop on it.
func TestUpDroppedAddonWithoutLayout(t *testing.T) {
	// Given an installed add-on whose layout was removed
	world := newFakeWorld(t)
	address := world.writeLocalBundle(t, filepath.Join(t.TempDir(), "addon.oci"), "addon")
	stackWithAddon := Stack{Manifest: newShopManifestWithAddon(t, address)}
	if _, err := world.engine.Up(t.Context(), stackWithAddon, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	delete(world.bundles.bundles, address)
	for digestAddress := range world.bundles.digests {
		if strings.HasPrefix(digestAddress, "oci:") {
			delete(world.bundles.digests, digestAddress)
		}
	}

	// When the manifest does not list it any more
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then it is uninstalled
	if actions := world.listActions(); !slices.Contains(actions, "uninstall addon") {
		t.Errorf("expected the add-on uninstalled, got %v", actions)
	}
}

// The next command may run in another folder.
func TestUpRecordsAbsolutePathOfLocalBundle(t *testing.T) {
	world := newFakeWorld(t)
	t.Chdir(t.TempDir())
	world.writeLocalBundle(t, "addon.oci", "addon")
	shopWithAddon := newShopManifestWithAddon(t, "oci:addon.oci")
	shopWithAddon.BaseDirectory = ""
	stack := Stack{Manifest: shopWithAddon}

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	recordedAddress := loadStackRecords(t, world, stack).Installations["addon"].Bundle.Address
	if !filepath.IsAbs(strings.TrimPrefix(recordedAddress, "oci:")) {
		t.Errorf("expected an absolute path, got %s", recordedAddress)
	}
}

// No target pulls from the disk of the caller: the plan says it, before an installer
// starts.
func TestPlanUpLocalImages(t *testing.T) {
	world := newFakeWorld(t)
	address := world.writeLocalBundle(t, filepath.Join(t.TempDir(), "my bundles", "addon.oci"), "addon")
	bundleWithImages := world.bundles.bundles[address]
	installerImage := bundleWithImages.Document.InvocationImages[0].Image
	bundleWithImages.Images = map[string]string{
		installerImage: address + "@sha256:" + strings.Repeat("a", 64),
	}
	world.bundles.bundles[address] = bundleWithImages

	stack := Stack{Manifest: newShopManifestWithAddon(t, address)}
	_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})

	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Fatalf("expected error %v, got %v", errdefs.ErrPrecondition, err)
	}
	expectedError := "addon: the target pulls the images of the bundle, but they are only in " + address + "\n" +
		"  Set target.images to load, so that nemo loads the images. Or copy the bundle to a registry that the target can pull from, with nemo bundle copy."
	if err.Error() != expectedError {
		t.Errorf("expected error %q, got %q", expectedError, err)
	}
	remedy := errdefs.AsDiagnostics(err)[0].Remedy
	if remedy.Code != errdefs.RemedyCopyBundle || remedy.BundleAddress != address {
		t.Errorf("expected the remedy to copy %s, got %+v", address, remedy)
	}
}

// Up, build again, down: the former build is in the records alone.
func TestUpAndDownWithRebuiltBundles(t *testing.T) {
	for name, recordsStore := range map[string]records.Store{
		"records in the home": nil,
		"records elsewhere":   memory.New(nil),
	} {
		t.Run(name, func(t *testing.T) {
			world := newFakeWorld(t)
			buildFolder := t.TempDir()
			newStack := func(installationNames ...string) Stack {
				stackManifest := &manifest.Manifest{
					SchemaVersion: 1,
					Name:          "shop",
					BaseDirectory: buildFolder,
					Target:        manifest.Target{Orchestrator: "swarm"},
					Remote:        "oci:{{.Component}}.oci",
				}
				for _, installationName := range installationNames {
					stackManifest.Installations = append(stackManifest.Installations, manifest.Installation{
						Name:   installationName,
						Bundle: manifest.BundleRef{Version: "1.0.0"},
					})
				}
				return Stack{Manifest: stackManifest, Records: recordsStore}
			}
			// buildBundles removes the former build.
			buildBundles := func() {
				world.bundles.digests = map[string]bundle.PulledBundle{}
				world.bundles.bundles = map[string]load.Bundle{}
				world.buildCount++
				world.writeLocalBundle(t, filepath.Join(buildFolder, "web.oci"), "web")
				world.writeLocalBundle(t, filepath.Join(buildFolder, "worker.oci"), "worker")
			}

			// Given a stack installed from a first build
			buildBundles()
			if _, err := world.engine.Up(t.Context(), newStack("web", "worker"), UpOptions{}); err != nil {
				t.Fatal(err)
			}
			installActions := world.listActions()
			slices.Sort(installActions)
			checkActions(t, installActions, "install web", "install worker")

			// When a second build drops worker, and the stack is uninstalled after a third
			buildBundles()
			if _, err := world.engine.Up(t.Context(), newStack("web"), UpOptions{}); err != nil {
				t.Fatal(err)
			}
			buildBundles()
			if _, err := world.engine.Down(t.Context(), newStack("web"), DownOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then the former bundles were still there
			checkActions(t, world.listActions()[2:], "upgrade web", "uninstall worker", "uninstall web")
		})
	}
}
