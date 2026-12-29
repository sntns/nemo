package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// listLoadedImages returns the images that nemo loaded on the target, sorted by name. An
// image that was loaded twice is there twice.
func (w *fakeWorld) listLoadedImages() []string {
	var loadedImages []string
	for _, call := range w.target.Calls() {
		imageName, ok := strings.CutPrefix(call, "load image/")
		if ok {
			loadedImages = append(loadedImages, imageName)
		}
	}
	slices.Sort(loadedImages)
	return loadedImages
}

// handleMirroredInstallers runs the installers that are in the registry
// mirror.example.com. The target has the image of an installer once it ran.
func (w *fakeWorld) handleMirroredInstallers() {
	w.driver.RegisterProgram("mirror.example.com/shop", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		w.target.AddPulledImages(operation.Image)
		if operation.Action == "io.cnab.status" {
			return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
		}
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
}

// listImagesToLoad returns the images that a plan loads, sorted by name.
func listImagesToLoad(reviewedPlan *plan.Plan) []string {
	var images []string
	for _, node := range reviewedPlan.Nodes {
		if node.Action == plan.ActionLoad {
			images = append(images, node.Name)
		}
	}
	slices.Sort(images)
	return images
}

// decodeRelocationMapping returns where an installer is told that its images are.
func decodeRelocationMapping(t *testing.T, operation driver.Operation) map[string]string {
	t.Helper()
	var relocationMapping map[string]string
	err := json.Unmarshal(operation.Files["/cnab/app/relocation-mapping.json"], &relocationMapping)
	if err != nil {
		t.Fatal(err)
	}
	return relocationMapping
}

// The images that the first installers need come first, so that these do not wait for the
// images of the others.
func TestPlanUpOrdersImagesByNeed(t *testing.T) {
	world, _, shop := newWorldWithLayouts(t)

	upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var orderedImages []string
	for _, node := range upPlan.Nodes {
		if node.Action == plan.ActionLoad {
			orderedImages = append(orderedImages, node.Name)
		}
	}
	expectedImages := []string{
		formatLoadedImage("gill", "1"),
		formatLoadedImage("shop/database", "1"),
		formatLoadedImage("shop/api", "1"),
	}
	if !slices.Equal(orderedImages, expectedImages) {
		t.Errorf("expected the images of database, then those of api, which depends on it: %v, got %v", expectedImages, orderedImages)
	}
}

// Installers keep their slot while their services start. The other images are sent meanwhile.
func TestUpLoadsImagesWhileNoInstallerCanStart(t *testing.T) {
	world, _, shop := newWorldWithLayouts(t)
	world.engine.slots = make(chan struct{}, 1)
	world.engine.slots <- struct{}{}
	upError := make(chan error, 1)
	go func() {
		_, err := world.engine.Up(t.Context(), shop, UpOptions{})
		upError <- err
	}()

	deadline := time.Now().Add(5 * time.Second)
	for len(world.listLoadedImages()) < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := world.listLoadedImages(); len(got) != 3 {
		t.Errorf("expected the 3 images to be loaded, got %v", got)
	}
	<-world.engine.slots
	if err := <-upError; err != nil {
		t.Fatal(err)
	}
}

func TestUpLoadImages(t *testing.T) {
	tests := []struct {
		name               string
		isLegacyImageStore bool
	}{
		{
			name: "containerd image store",
		},
		{
			name:               "legacy image store",
			isLegacyImageStore: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			if tc.isLegacyImageStore {
				world.target.UseLegacyImageStore()
			}
			expectedImages := []string{
				formatLoadedImage("gill", "1"),
				formatLoadedImage("shop/api", "1"),
				formatLoadedImage("shop/database", "1"),
			}

			// The plan lists the images, and loads none.
			upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := listImagesToLoad(upPlan); !slices.Equal(got, expectedImages) {
				t.Fatalf("expected a plan that loads %v, got %v", expectedImages, got)
			}
			if got := world.listLoadedImages(); len(got) > 0 {
				t.Fatalf("expected the plan to load nothing, got %v", got)
			}
			if !strings.Contains(upPlan.String(), "3 images") {
				t.Errorf("expected a text with 3 images, got\n%s", upPlan)
			}

			// The first up loads them all, then runs the installers.
			result, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := world.listLoadedImages(); !slices.Equal(got, expectedImages) {
				t.Errorf("expected %v loaded, got %v", expectedImages, got)
			}
			expectedActions := []string{"install database", "install api"}
			if got := world.listActions(); !slices.Equal(got, expectedActions) {
				t.Errorf("expected %v, got %v", expectedActions, got)
			}
			if len(result.Nodes) != 6 {
				t.Errorf("expected three images, a network and two installations, got %+v", result.Nodes)
			}

			// Each installer runs from the loaded image, and is told where its images are.
			for _, operation := range world.driver.Operations() {
				serviceImage := "shop/" + operation.Installation
				expectedInstaller := formatLoadedImage("gill", "1")
				expectedService := formatLoadedImage(serviceImage, "1")
				if tc.isLegacyImageStore {
					expectedInstaller = computeImageConfigDigest("gill", "1")
					expectedService = computeImageConfigDigest(serviceImage, "1")
				}
				if operation.Image != formatLoadedImage("gill", "1") {
					t.Errorf("%s: expected the image %s, got %s", operation.Installation, formatLoadedImage("gill", "1"), operation.Image)
				}
				if operation.LoadedImage != expectedInstaller {
					t.Errorf("%s: expected the loaded image %s, got %s", operation.Installation, expectedInstaller, operation.LoadedImage)
				}
				relocationMapping := decodeRelocationMapping(t, operation)
				if got := relocationMapping["gill:dev"]; got != expectedInstaller {
					t.Errorf("%s: expected gill:dev at %s, got %s", operation.Installation, expectedInstaller, got)
				}
				if got := relocationMapping[serviceImage+":dev"]; got != expectedService {
					t.Errorf("%s: expected %s:dev at %s, got %s", operation.Installation, serviceImage, expectedService, got)
				}
			}

			// The second up loads nothing.
			_, err = world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Errorf("expected the second up to succeed, got %v", err)
			}
			if got := world.listLoadedImages(); len(got) != 3 {
				t.Errorf("expected nothing more loaded by the second up, got %v", got)
			}

			// An up loads the image that was built again, and no other.
			layouts.buildBundle(t, "api", "1.4.0", "2")
			_, err = world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Errorf("expected the up of a new build to succeed, got %v", err)
			}
			loadedImages := world.listLoadedImages()
			if len(loadedImages) != 4 {
				t.Errorf("expected one image more, got %v", loadedImages)
			}
			if !slices.Contains(loadedImages, formatLoadedImage("shop/api", "2")) {
				t.Errorf("expected the new build of shop/api loaded, got %v", loadedImages)
			}
		})
	}
}

// What is installed may be another build than the one of the layout, and the layout may
// be gone.
func TestDownAfterLayoutsChanged(t *testing.T) {
	tests := []struct {
		name          string
		changeLayouts func(t *testing.T, layouts *fakeLayouts)
	}{
		{
			name:          "same layouts",
			changeLayouts: func(*testing.T, *fakeLayouts) {},
		},
		{
			name: "removed layouts",
			changeLayouts: func(_ *testing.T, layouts *fakeLayouts) {
				layouts.removeAll()
			},
		},
		{
			name: "another build",
			changeLayouts: func(t *testing.T, layouts *fakeLayouts) {
				layouts.removeAll()
				layouts.buildBundle(t, "api", "1.4.0", "2")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, whose layouts changed and whose target has more machines
			world, layouts, shop := newWorldWithLayouts(t)
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			tc.changeLayouts(t, layouts)
			world.target.SetMachine(target.Machine{
				Platform:          "linux/arm64",
				OtherMachineCount: 2,
			})

			// When a down removes the images too
			_, err = world.engine.Down(t.Context(), shop, DownOptions{RemoveImages: true})
			if err != nil {
				t.Fatal(err)
			}

			// Then it uninstalls all, loads nothing and removes what was loaded
			expectedActions := []string{"uninstall api", "uninstall database"}
			if got := world.listActions()[2:]; !slices.Equal(got, expectedActions) {
				t.Errorf("expected %v, got %v", expectedActions, got)
			}
			if got := world.listLoadedImages(); len(got) != 3 {
				t.Errorf("expected nothing more loaded, got %v", got)
			}
			expectedImages := []string{
				formatLoadedImage("gill", "1"),
				formatLoadedImage("shop/api", "1"),
				formatLoadedImage("shop/database", "1"),
			}
			if got := world.target.RemovedImages(); !slices.Equal(got, expectedImages) {
				t.Errorf("expected the images %v removed, got %v", expectedImages, got)
			}
		})
	}
}

// docker image prune --all removes the image of an installer: no container runs from it.
func TestDownAfterInstallerImageIsPruned(t *testing.T) {
	world, layouts, shop := newWorldWithLayouts(t)
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// The layout still has the installer: the down loads it.
	world.target.RemoveImagesContaining("gill")
	_, err = world.engine.Down(t.Context(), shop, DownOptions{
		Installations: []string{"api"},
		RemoveImages:  true,
	})
	if err != nil {
		t.Fatalf("expected the down to load the installer, got %v", err)
	}
	if got := world.listLoadedImages(); len(got) != 4 {
		t.Fatalf("expected one image more, got %v", got)
	}

	// Nothing has it any more: the plan says what is missing.
	world.target.RemoveImagesContaining("gill")
	layouts.removeAll()
	_, err = world.engine.PlanDown(t.Context(), shop, DownOptions{})
	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	expectedTexts := []string{
		"database: the installer image is no longer on the target",
		layouts.bundleAddress("database"),
		plan.ShortenImageDigest(formatLoadedImage("gill", "1")),
		"is not there",
		"Restore the bundle",
	}
	for _, expectedText := range expectedTexts {
		if !strings.Contains(err.Error(), expectedText) {
			t.Errorf("expected %q in the error, got %v", expectedText, err)
		}
	}
	expectedActions := []string{"uninstall api"}
	if got := world.listActions()[2:]; !slices.Equal(got, expectedActions) {
		t.Errorf("expected %v, got %v", expectedActions, got)
	}
}

// The two bundles have the same installer: it is loaded from the layout that remains.
func TestDownLoadsInstallerFromAnotherLayout(t *testing.T) {
	for _, removedLayout := range []string{"api", "database"} {
		t.Run("without the layout of "+removedLayout, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			world.target.RemoveImagesContaining("gill")
			maps.DeleteFunc(layouts.existingImages, func(imageAddress string, _ bool) bool {
				return strings.HasPrefix(imageAddress, layouts.bundleAddress(removedLayout))
			})

			_, err = world.engine.Down(t.Context(), shop, DownOptions{})
			if err != nil {
				t.Errorf("expected the down to succeed, got %v", err)
			}
			if got := world.listLoadedImages(); len(got) != 4 {
				t.Errorf("expected the installer loaded again, got %v", got)
			}
		})
	}
}

// terraform plan says that nothing changes after an apply.
func TestPlanUpOnChangeAfterImagesAreLoaded(t *testing.T) {
	world, _, shop := newWorldWithLayouts(t)
	onChange := UpOptions{
		Policy:        plan.PolicyOnChange,
		CheckStatuses: true,
	}
	firstPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	_, err = world.engine.Apply(t.Context(), shop, firstPlan, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}

	secondPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPlan.Nodes) > 0 {
		t.Errorf("expected no change, got %s", secondPlan)
	}
	if len(secondPlan.Notes) > 0 {
		t.Errorf("expected no note, got %v", secondPlan.Notes)
	}
	if len(secondPlan.Warnings) > 0 {
		t.Errorf("expected no warning, got %v", secondPlan.Warnings)
	}
	if got := world.listActions(); !slices.Contains(got, "io.cnab.status api") {
		t.Errorf("expected the plan to read the status of api, got %v", got)
	}
}

// Between a plan and its apply, another stack may load an image that both have, and a
// person may remove one.
func TestApplyAfterImagesChanged(t *testing.T) {
	tests := []struct {
		name         string
		isInstalled  bool
		changeImages func(t *testing.T, world *fakeWorld, layouts *fakeLayouts)
	}{
		{
			name: "loaded by another stack",
			changeImages: func(t *testing.T, world *fakeWorld, layouts *fakeLayouts) {
				installerAddress := layouts.bundleAddress("api") + "@" + computeImageDigest("gill", "1")
				installerImage, err := layouts.OpenImage(t.Context(), installerAddress, "linux/arm64")
				if err != nil {
					t.Fatal(err)
				}
				installerImage.Name = formatLoadedImage("gill", "1")
				err = world.target.LoadImage(t.Context(), installerImage, func(int64) {})
				if err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:        "removed by a person",
			isInstalled: true,
			changeImages: func(_ *testing.T, world *fakeWorld, _ *fakeLayouts) {
				world.target.RemoveImagesContaining("shop/api")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			if tc.isInstalled {
				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if err != nil {
					t.Fatal(err)
				}
			}
			reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			tc.changeImages(t, world, layouts)

			_, err = world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
			if err != nil {
				t.Errorf("expected the reviewed plan to be applied, got %v", err)
			}
		})
	}
}

func TestUpImagesThatCannotBeLoaded(t *testing.T) {
	tests := []struct {
		name          string
		change        func(world *fakeWorld, layouts *fakeLayouts)
		expectedError string
	}{
		{
			name: "several machines",
			change: func(world *fakeWorld, _ *fakeLayouts) {
				world.target.SetMachine(target.Machine{
					Platform:          "linux/arm64",
					OtherMachineCount: 2,
				})
			},
			expectedError: "target.images: load only sends images to one machine, but this target has 3",
		},
		{
			name: "another platform",
			change: func(world *fakeWorld, _ *fakeLayouts) {
				world.target.SetMachine(target.Machine{Platform: "linux/amd64"})
			},
			expectedError: "the image is available for linux/arm64, but not for linux/amd64",
		},
		{
			name: "orchestrator that loads no image",
			change: func(world *fakeWorld, _ *fakeLayouts) {
				world.wrapOrchestrator(func(opened *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
					return struct {
						orchestrator.Orchestrator
						orchestrator.NetworkManager
						orchestrator.VolumeManager
					}{
						Orchestrator:   opened,
						NetworkManager: opened,
						VolumeManager:  opened,
					}
				})
			},
			expectedError: "target.images: loading images is not supported on a swarm target",
		},
		{
			name: "bundle without the digest of an image",
			change: func(_ *fakeWorld, layouts *fakeLayouts) {
				apiBundle := layouts.bundles[layouts.bundleAddress("api")]
				delete(apiBundle.Images, "shop/api:dev")
			},
			expectedError: "api: image shop/api:dev has no digest in the bundle",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			tc.change(world, layouts)

			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			if got := world.target.Calls(); len(got) > 0 {
				t.Errorf("expected the target unchanged, got %v", got)
			}
			if got := world.listActions(); len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}

// An installer that runs in a cluster is pulled there: only the images of the services
// are loaded on the target.
func TestUpInstallerOutsideTarget(t *testing.T) {
	world, layouts, shop := newWorldWithLayouts(t)
	world.engine.plugins.Drivers["kubernetes"] = func(plugin.Config) (driver.Driver, error) {
		return clusterDriver{world.driver}, nil
	}
	shop.Manifest.Installer.Driver = "kubernetes"

	// A cluster cannot pull from a layout.
	_, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err == nil {
		t.Fatal("expected an installer in a layout to be refused")
	}
	expectedError := "api: the installer does not run on the target, but its image is only in " + layouts.bundleAddress("api")
	if !strings.Contains(err.Error(), expectedError) {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
	if !strings.Contains(err.Error(), "nemo bundle copy") {
		t.Errorf("expected the error to name nemo bundle copy, got %v", err)
	}

	// It pulls from a registry.
	world.handleMirroredInstallers()
	layouts.copyImagesToRegistry()
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := world.listLoadedImages(); len(got) != 2 {
		t.Errorf("expected the images of the two services loaded, got %v", got)
	}
	expectedInstaller := "mirror.example.com/shop@" + computeImageDigest("gill", "1")
	for _, operation := range world.driver.Operations() {
		if operation.Image != expectedInstaller {
			t.Errorf("%s: expected the installer %s, got %s", operation.Installation, expectedInstaller, operation.Image)
		}
		if operation.LoadedImage != "" {
			t.Errorf("%s: expected its installer pulled, got the loaded image %s", operation.Installation, operation.LoadedImage)
		}
	}
}

func TestUpDamagedImage(t *testing.T) {
	world, layouts, shop := newWorldWithLayouts(t)
	apiImageAddress := layouts.bundleAddress("api") + "@" + computeImageDigest("shop/api", "1")
	layouts.damagedImages[apiImageAddress] = true

	// The damaged image stops the installation that has it, and no other.
	result, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err == nil {
		t.Fatal("expected an error")
	}
	expectedActions := []string{"install database"}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Fatalf("expected %v, got %v", expectedActions, got)
	}
	apiIndex := slices.IndexFunc(result.Nodes, func(node plan.NodeResult) bool {
		return node.ID == "installation:api"
	})
	if apiIndex < 0 {
		t.Fatalf("expected the result of api, got %+v", result.Nodes)
	}
	apiResult := result.Nodes[apiIndex]
	if apiResult.Status != event.NotRun {
		t.Errorf("expected api not run, got %s", apiResult.Status)
	}
	if apiResult.Error != "image shop/api failed" {
		t.Errorf("expected the error %q, got %q", "image shop/api failed", apiResult.Error)
	}

	// Once it is repaired, the next up loads what is missing.
	clear(layouts.damagedImages)
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Errorf("expected the next up to succeed, got %v", err)
	}
	if got := world.listLoadedImages(); len(got) != 3 {
		t.Errorf("expected three images loaded, got %v", got)
	}
}

func TestInvokeLoadsInstallerImages(t *testing.T) {
	world, _, shop := newWorldWithLayouts(t)
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.target.RemoveImagesContaining("gill", "shop/api")

	_, err = world.engine.Invoke(t.Context(), shop, "api", "backup", InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := world.listLoadedImages(); len(got) != 4 {
		t.Errorf("expected the installer alone loaded again, got %v", got)
	}
	if got := world.listActions()[2]; got != "backup api" {
		t.Errorf("expected backup api, got %s", got)
	}
}

// The manifest does not load the images any more. What is installed was loaded: its
// installer is in no registry.
func TestDownAfterManifestStopsLoadingImages(t *testing.T) {
	world, layouts, shop := newWorldWithLayouts(t)
	world.target.UseLegacyImageStore()
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	layouts.removeAll()
	shop.Manifest.Target.Images = ""
	shop.Manifest.Installations = []manifest.Installation{}

	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range world.driver.Operations()[2:] {
		if operation.LoadedImage == "" {
			t.Errorf("%s %s: expected the loaded image, got %s pulled", operation.Action, operation.Installation, operation.Image)
		}
	}
}

// The registry that the manifest names now may not have the installers. The up fails, and
// what is installed can still be uninstalled.
func TestDownAfterFailedSwitchToRegistry(t *testing.T) {
	tests := []struct {
		name string
		// targetImages is what the manifest says of its images when the down runs.
		targetImages string
	}{
		{
			name:         "manifest that pulls",
			targetImages: "",
		},
		{
			name:         "manifest that loads",
			targetImages: "load",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a stack whose up from a registry failed
			world, layouts, shop := newWorldWithLayouts(t)
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			layouts.copyImagesToRegistry()
			shop.Manifest.Target.Images = ""
			_, err = world.engine.Up(t.Context(), shop, UpOptions{})
			if err == nil {
				t.Fatal("expected the up to fail: no driver has the image of the registry")
			}

			// When a down runs without the bundles
			layouts.removeAll()
			shop.Manifest.Target.Images = tc.targetImages
			_, err = world.engine.Down(t.Context(), shop, DownOptions{})

			// Then it uninstalls what the first up installed
			if err != nil {
				t.Errorf("expected the down to succeed, got %v", err)
			}
			expectedActions := []string{"uninstall api", "uninstall database"}
			if got := world.listActions()[2:]; !slices.Equal(got, expectedActions) {
				t.Errorf("expected %v, got %v", expectedActions, got)
			}
		})
	}
}

// An apply under on-change records where the bundles are now, and runs no installer. The
// target still has the images of the last run.
func TestDownAfterBundlesMoved(t *testing.T) {
	loadedImages := []string{
		formatLoadedImage("gill", "1"),
		formatLoadedImage("shop/api", "1"),
		formatLoadedImage("shop/database", "1"),
	}
	pulledImages := []string{
		"mirror.example.com/shop@" + computeImageDigest("gill", "1"),
		"mirror.example.com/shop@" + computeImageDigest("shop/api", "1"),
		"mirror.example.com/shop@" + computeImageDigest("shop/database", "1"),
	}
	tests := []struct {
		name string
		// The bundles are in layouts if the images are loaded, else in a registry.
		installedTargetImages string
		movedTargetImages     string
		installedImages       []string
	}{
		{
			name:                  "from layouts to a registry",
			installedTargetImages: "load",
			movedTargetImages:     "",
			installedImages:       loadedImages,
		},
		{
			name:                  "from a registry to layouts",
			installedTargetImages: "",
			movedTargetImages:     "load",
			installedImages:       pulledImages,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			world.handleMirroredInstallers()
			layoutBundles := maps.Clone(layouts.bundles)
			moveBundles := func(targetImages string) {
				layouts.bundles = maps.Clone(layoutBundles)
				if targetImages == "" {
					layouts.copyImagesToRegistry()
				}
				shop.Manifest.Target.Images = targetImages
			}
			onChange := UpOptions{
				Policy:        plan.PolicyOnChange,
				CheckStatuses: true,
			}

			// Given an installed stack, whose bundles are moved
			moveBundles(tc.installedTargetImages)
			_, err := world.engine.Up(t.Context(), shop, onChange)
			if err != nil {
				t.Fatal(err)
			}
			world.target.AddPulledImages(tc.installedImages...)
			moveBundles(tc.movedTargetImages)
			if tc.movedTargetImages == "" {
				world.driver.RegisterProgram("mirror.example.com/shop", nil)
			}

			// When it is applied again, then only the first plan has a note, and none has a change
			for planIndex, expectedNoteCount := range []int{1, 0, 0} {
				upPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
				if err != nil {
					t.Fatal(err)
				}
				if len(upPlan.Nodes) > 0 {
					t.Fatalf("plan %d: expected no change, got %s", planIndex, upPlan)
				}
				if len(upPlan.Warnings) > 0 {
					t.Fatalf("plan %d: expected no warning, got %v", planIndex, upPlan.Warnings)
				}
				if len(upPlan.Notes) != expectedNoteCount {
					t.Fatalf("plan %d: expected %d notes, got %v", planIndex, expectedNoteCount, upPlan.Notes)
				}
				_, err = world.engine.Apply(t.Context(), shop, upPlan, ApplyOptions{})
				if err != nil {
					t.Fatal(err)
				}
			}

			// And a down runs with what the target has, and leaves no image
			layouts.removeAll()
			loadCount := len(world.listLoadedImages())
			_, err = world.engine.Down(t.Context(), shop, DownOptions{RemoveImages: true})
			if err != nil {
				t.Fatal(err)
			}
			if got := world.listLoadedImages(); len(got) != loadCount {
				t.Fatalf("expected the down to load nothing, got %v", got)
			}
			remainingImages, err := world.target.FindImages(t.Context(), slices.Concat(loadedImages, pulledImages))
			if err != nil {
				t.Fatal(err)
			}
			if len(remainingImages) > 0 {
				t.Errorf("expected no image left, got %v", remainingImages)
			}
		})
	}
}

// The relocation mapping says where an image is: on the target if nemo loaded it, else
// where the bundle was copied.
func TestUpRelocationMapping(t *testing.T) {
	tests := []struct {
		name              string
		driver            string
		isBuiltByAnother  bool
		isInRegistry      bool
		expectedInstaller string
		expectedService   string
		expectedError     string
	}{
		{
			name:              "bundle of nemo",
			isInRegistry:      true,
			expectedInstaller: formatLoadedImage("gill", "1"),
			expectedService:   formatLoadedImage("shop/api", "1"),
		},
		{
			name:              "bundle of nemo, installer outside the target",
			driver:            "kubernetes",
			isInRegistry:      true,
			expectedInstaller: "mirror.example.com/shop@" + computeImageDigest("gill", "1"),
			expectedService:   formatLoadedImage("shop/api", "1"),
		},
		{
			name:              "bundle of another tool",
			isBuiltByAnother:  true,
			isInRegistry:      true,
			expectedInstaller: formatLoadedImage("gill", "1"),
			expectedService:   "mirror.example.com/shop@" + computeImageDigest("shop/api", "1"),
		},
		{
			name:              "bundle of another tool, installer outside the target",
			driver:            "kubernetes",
			isBuiltByAnother:  true,
			isInRegistry:      true,
			expectedInstaller: "mirror.example.com/shop@" + computeImageDigest("gill", "1"),
			expectedService:   "mirror.example.com/shop@" + computeImageDigest("shop/api", "1"),
		},
		{
			name:             "bundle of another tool in a layout",
			isBuiltByAnother: true,
			expectedError:    "api: image shop/api:dev is only in oci:",
		},
		{
			name:             "bundle of another tool in a layout, installer outside the target",
			driver:           "kubernetes",
			isBuiltByAnother: true,
			expectedError:    "api: the installer does not run on the target, but its image is only in oci:",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			world.handleMirroredInstallers()
			world.engine.plugins.Drivers["kubernetes"] = func(plugin.Config) (driver.Driver, error) {
				return clusterDriver{world.driver}, nil
			}
			shop.Manifest.Installer.Driver = tc.driver
			if tc.isBuiltByAnother {
				layouts.removeNemoExtensions(t)
			}
			if tc.isInRegistry {
				layouts.copyImagesToRegistry()
			}

			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				if got := world.listActions(); len(got) > 0 {
					t.Errorf("expected no installer run, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			apiInstall := world.driver.Operations()[1]
			if apiInstall.Image != tc.expectedInstaller {
				t.Errorf("expected the installer %s, got %s", tc.expectedInstaller, apiInstall.Image)
			}
			expectedMapping := map[string]string{
				"gill:dev":     tc.expectedInstaller,
				"shop/api:dev": tc.expectedService,
			}
			if got := decodeRelocationMapping(t, apiInstall); !maps.Equal(got, expectedMapping) {
				t.Errorf("expected the relocation mapping %v, got %v", expectedMapping, got)
			}
		})
	}
}

// Two stacks have the same installer. It is removed by a prune, or by the down of one of
// them with its images.
func TestApplyAfterSharedInstallerIsRemoved(t *testing.T) {
	// Given two installed stacks, without the image of their installer
	world, layouts, shop := newWorldWithLayouts(t)
	blog := layouts.newStack(t, strings.Replace(manifestWithLoadedImages, "name: shop", "name: blog", 1))
	stacks := []Stack{shop, blog}
	onChange := UpOptions{
		Policy:        plan.PolicyOnChange,
		CheckStatuses: true,
	}
	for _, stack := range stacks {
		_, err := world.engine.Up(t.Context(), stack, onChange)
		if err != nil {
			t.Fatal(err)
		}
	}
	world.target.RemoveImagesContaining("gill")
	loadCount := len(world.listLoadedImages())

	// When nothing changes, then a plan only warns, and its apply loads nothing
	for _, stack := range stacks {
		unchangedPlan, err := world.engine.PlanUp(t.Context(), stack, onChange)
		if err != nil {
			t.Fatal(err)
		}
		if len(unchangedPlan.Nodes) > 0 {
			t.Fatalf("%s: expected no change, got %s", stack.Manifest.Name, unchangedPlan)
		}
		if len(unchangedPlan.Warnings) != 2 {
			t.Fatalf("%s: expected a warning per installation, got %v", stack.Manifest.Name, unchangedPlan.Warnings)
		}
		if got := unchangedPlan.Warnings[0].Summary; !strings.Contains(got, "installer image") {
			t.Fatalf("%s: expected a warning about the image of its installer, got %q", stack.Manifest.Name, got)
		}
		_, err = world.engine.Apply(t.Context(), stack, unchangedPlan, ApplyOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := world.listLoadedImages(); len(got) != loadCount {
		t.Errorf("expected nothing loaded, got %v", got)
	}

	// When an installation changes in both, then both plans load the installer
	expectedImages := []string{formatLoadedImage("gill", "1")}
	var changePlans []*plan.Plan
	for _, stack := range stacks {
		stack.Manifest.Installations[1].Parameters = map[string]manifest.Value{
			"log-level": manifest.NewLiteralValue("debug"),
		}
		changePlan, err := world.engine.PlanUp(t.Context(), stack, onChange)
		if err != nil {
			t.Fatal(err)
		}
		if got := listImagesToLoad(changePlan); !slices.Equal(got, expectedImages) {
			t.Fatalf("%s: expected a plan that loads %v, got %v", stack.Manifest.Name, expectedImages, got)
		}
		changePlans = append(changePlans, changePlan)
	}

	// And only the first apply loads it
	for i, stack := range stacks {
		_, err := world.engine.Apply(t.Context(), stack, changePlans[i], ApplyOptions{})
		if err != nil {
			t.Errorf("%s: expected its plan to be applied, got %v", stack.Manifest.Name, err)
		}
	}
	if got := world.listLoadedImages(); len(got) != loadCount+1 {
		t.Errorf("expected the installer loaded once, got %v", got)
	}
}

// What was installed from a layout cannot be uninstalled by a driver that reads none.
func TestInstallerInLayoutWithDriverOutsideTarget(t *testing.T) {
	world, _, shop := newWorldWithLayouts(t)
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.engine.plugins.Drivers["kubernetes"] = func(plugin.Config) (driver.Driver, error) {
		return clusterDriver{world.driver}, nil
	}
	shop.Manifest.Installer.Driver = "kubernetes"

	_, planError := world.engine.PlanDown(t.Context(), shop, DownOptions{})
	_, invokeError := world.engine.Invoke(t.Context(), shop, "api", "backup", InvokeOptions{})

	const expectedError = "api: the installer does not run on the target, but its image is only in oci:"
	if !errors.Is(planError, errdefs.ErrPrecondition) {
		t.Errorf("PlanDown: expected ErrPrecondition, got %v", planError)
	}
	if planError == nil || !strings.Contains(planError.Error(), expectedError) {
		t.Errorf("PlanDown: expected the error %q, got %v", expectedError, planError)
	}
	if !errors.Is(invokeError, errdefs.ErrPrecondition) {
		t.Errorf("Invoke: expected ErrPrecondition, got %v", invokeError)
	}
	if invokeError == nil || !strings.Contains(invokeError.Error(), expectedError) {
		t.Errorf("Invoke: expected the error %q, got %v", expectedError, invokeError)
	}
	if got := world.listActions(); len(got) != 2 {
		t.Errorf("expected nothing run after the up, got %v", got)
	}
}

func TestPlanUpLoadImagesWithoutOrchestrator(t *testing.T) {
	world, layouts, _ := newWorldWithLayouts(t)
	layouts.removeNemoExtensions(t)
	layouts.copyImagesToRegistry()
	shop := layouts.newStack(t, strings.Replace(manifestWithLoadedImages, "  orchestrator: swarm\n", "", 1))

	_, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	const expectedError = "target.orchestrator: required to load images on the target"
	if !strings.HasPrefix(err.Error(), expectedError) {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
}

// The installers ran outside the target: nemo loaded the images of the services alone.
// The driver that runs on the target pulls them.
func TestDownAfterInstallersRanOutsideTarget(t *testing.T) {
	world, layouts, shop := newWorldWithLayouts(t)
	world.handleMirroredInstallers()
	layouts.copyImagesToRegistry()
	world.engine.plugins.Drivers["kubernetes"] = func(plugin.Config) (driver.Driver, error) {
		return clusterDriver{world.driver}, nil
	}
	shop.Manifest.Installer.Driver = "kubernetes"
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	shop.Manifest.Installer.Driver = ""
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range world.driver.Operations()[2:] {
		if operation.LoadedImage != "" {
			t.Errorf("%s %s: expected its installer pulled, got the loaded image %s", operation.Action, operation.Installation, operation.LoadedImage)
		}
		if !strings.HasPrefix(operation.Image, "mirror.example.com/shop@") {
			t.Errorf("%s %s: expected an installer of mirror.example.com, got %s", operation.Action, operation.Installation, operation.Image)
		}
	}
}
