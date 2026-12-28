//go:build integration

package builtins_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
)

// testImagePrefix starts the name of every image of these tests.
const testImagePrefix = "nemo-test-"

// siteYAML is the compose file of a bundle: a service that goes on, and a job.
const siteYAML = `x-nemo-bundle: {name: NAME}
services:
  NAME: {image: "nemo-test-server:dev", pull_policy: always}
  NAME-job: {image: "nemo-test-server:dev", command: [once], deploy: {mode: replicated-job}}
`

// loadEnv is a stack whose bundles are in layouts, on testDaemon: no registry
// has any of it.
type loadEnv struct {
	t            *testing.T
	dockerClient client.APIClient
	engine       *engine.Engine
	events       event.Recorder
	// folder has the layouts of the images, and those of the bundles in out.
	folder    string
	stackName string
	stack     engine.Stack
}

func newLoadEnv(t *testing.T, orchestratorName string, installationNames ...string) *loadEnv {
	t.Helper()
	env := &loadEnv{
		t:            t,
		dockerClient: testDaemon.Client,
		folder:       t.TempDir(),
		stackName:    "nemo-test-loads-" + orchestratorName,
	}
	var err error
	env.engine, err = engine.New(
		engine.WithPlugins(builtins.Plugins()),
		engine.WithHome(t.TempDir()),
		engine.WithEvents(&env.events),
	)
	if err != nil {
		t.Fatal(err)
	}

	stackYAML := fmt.Sprintf(`schemaVersion: 1
name: %s
remote: oci:out/{{ .Component }}.oci
target: {orchestrator: %s, images: load}
installations:
`, env.stackName, orchestratorName)
	for _, installationName := range installationNames {
		stackYAML += fmt.Sprintf("  - {name: %s, bundle: {version: 1.0.0}}\n", installationName)
	}
	stackManifest, err := manifest.Decode([]byte(stackYAML), env.folder)
	if err != nil {
		t.Fatal(err)
	}
	env.stack = engine.Stack{Manifest: stackManifest}
	t.Cleanup(env.removeAll)
	return env
}

// removeAll removes what a test that failed left.
func (env *loadEnv) removeAll() {
	ctx := context.Background()
	services, err := env.dockerClient.ServiceList(ctx, client.ServiceListOptions{
		Filters: client.Filters{}.Add("label", labels.Stack+"="+env.stackName),
	})
	if err == nil {
		for _, service := range services.Items {
			_, _ = env.dockerClient.ServiceRemove(ctx, service.ID, client.ServiceRemoveOptions{})
		}
	}
	for _, stackLabel := range []string{labels.Stack, labels.RunStack} {
		containers, err := env.dockerClient.ContainerList(ctx, client.ContainerListOptions{
			All:     true,
			Filters: client.Filters{}.Add("label", stackLabel+"="+env.stackName),
		})
		if err != nil {
			continue
		}
		for _, containerSummary := range containers.Items {
			_, _ = env.dockerClient.ContainerRemove(ctx, containerSummary.ID, client.ContainerRemoveOptions{Force: true})
		}
	}
	for _, imageTag := range env.listImageTags() {
		_, _ = env.dockerClient.ImageRemove(ctx, imageTag, client.ImageRemoveOptions{Force: true})
	}
	_, _ = env.dockerClient.NetworkRemove(ctx, env.stackName+"_default", client.NetworkRemoveOptions{})
}

// listImageTags returns the tags of the images of these tests that the Docker has.
func (env *loadEnv) listImageTags() []string {
	env.t.Helper()
	images, err := env.dockerClient.ImageList(context.Background(), client.ImageListOptions{All: true})
	if err != nil {
		env.t.Fatal(err)
	}
	var imageTags []string
	for _, imageSummary := range images.Items {
		for _, imageTag := range imageSummary.RepoTags {
			if strings.HasPrefix(imageTag, testImagePrefix) {
				imageTags = append(imageTags, imageTag)
			}
		}
	}
	return imageTags
}

// buildSiteBundle builds the bundle of an installation, with the images of the folder.
func (env *loadEnv) buildSiteBundle(bundleName string) {
	env.t.Helper()
	composeFile := filepath.Join(env.folder, bundleName+".yaml")
	if err := os.WriteFile(composeFile, []byte(strings.ReplaceAll(siteYAML, "NAME", bundleName)), 0o600); err != nil {
		env.t.Fatal(err)
	}
	_, err := env.engine.BuildBundle(env.t.Context(), engine.BuildOptions{
		Files:   []string{composeFile},
		Version: "1.0.0",
		Images: map[string]string{
			"nemo-test-server:dev": "oci:" + filepath.Join(env.folder, "nemo-test-server.oci"),
		},
		InstallerImage: "oci:" + filepath.Join(env.folder, "nemo-test-gill.oci"),
		Destination:    "oci:" + filepath.Join(env.folder, "out", bundleName+".oci"),
	})
	if err != nil {
		env.t.Fatal(err)
	}
}

// mustUp brings the stack up, and returns the images that it loaded: gill, server.
func (env *loadEnv) mustUp() []string {
	env.t.Helper()
	formerEventCount := len(env.events.Events())
	if _, err := env.engine.Up(env.t.Context(), env.stack, engine.UpOptions{Policy: plan.PolicyConverge}); err != nil {
		env.t.Fatal(err)
	}
	return env.listLoadedImages(formerEventCount)
}

// mustDown takes the stack down with its images, and returns those that it loaded.
func (env *loadEnv) mustDown() []string {
	env.t.Helper()
	formerEventCount := len(env.events.Events())
	if _, err := env.engine.Down(env.t.Context(), env.stack, engine.DownOptions{RemoveImages: true}); err != nil {
		env.t.Fatal(err)
	}
	return env.listLoadedImages(formerEventCount)
}

// listLoadedImages returns the images that nemo said that it loaded, but in its first
// events.
func (env *loadEnv) listLoadedImages(formerEventCount int) []string {
	env.t.Helper()
	var loadedImages []string
	for _, recordedEvent := range env.events.Events()[formerEventCount:] {
		if recordedEvent.Kind != event.Step || recordedEvent.Action != event.Action(plan.ActionLoad) || recordedEvent.Status != event.Done {
			continue
		}
		imageName := strings.TrimPrefix(recordedEvent.NodeID, plan.LoadImageNodeID(""))
		repository, _, _ := strings.Cut(imageName, "@")
		loadedImages = append(loadedImages, strings.TrimPrefix(repository, testImagePrefix))
	}
	slices.Sort(loadedImages)
	return loadedImages
}

// getRunningContainer returns the ID of the only container of a service.
func (env *loadEnv) getRunningContainer(serviceName string) string {
	env.t.Helper()
	containers, err := env.dockerClient.ContainerList(env.t.Context(), client.ContainerListOptions{
		Filters: client.Filters{}.Add("label", labels.Stack+"="+env.stackName, labels.Service+"="+serviceName),
	})
	if err != nil {
		env.t.Fatal(err)
	}
	if len(containers.Items) != 1 {
		env.t.Fatalf("expected one container of %s, got %+v", serviceName, containers.Items)
	}
	if containers.Items[0].State != container.StateRunning {
		env.t.Fatalf("expected %s to run, got %+v", serviceName, containers.Items[0])
	}
	return containers.Items[0].ID
}

// checkServiceOutput checks what the only container of a service printed.
func (env *loadEnv) checkServiceOutput(serviceName, expectedOutput string) {
	env.t.Helper()
	logs, err := env.dockerClient.ContainerLogs(env.t.Context(), env.getRunningContainer(serviceName), client.ContainerLogsOptions{ShowStdout: true})
	if err != nil {
		env.t.Fatal(err)
	}
	defer logs.Close()
	var buildOutput bytes.Buffer
	if _, err := stdcopy.StdCopy(&buildOutput, io.Discard, logs); err != nil {
		env.t.Fatal(err)
	}
	if buildOutput.String() != expectedOutput {
		env.t.Errorf("expected %s to print %q, got %q", serviceName, expectedOutput, buildOutput.String())
	}
}

// newSiteEnv builds the bundles api and web, with the gill of this tree.
func newSiteEnv(t *testing.T, orchestratorName string) *loadEnv {
	t.Helper()
	env := newLoadEnv(t, orchestratorName, "api", "web")
	gillIndex := buildImageIndex(t, "../../cmd/gill", "", "cnab/app/run", "gill")
	writeImageLayout(t, env.folder, "nemo-test-gill", gillIndex)
	serverIndex := buildImageIndex(t, "./testdata/server", "-X main.build=1", "server")
	writeImageLayout(t, env.folder, "nemo-test-server", serverIndex)
	env.buildSiteBundle("api")
	env.buildSiteBundle("web")
	return env
}

func TestLoadImages(t *testing.T) {
	for _, orchestratorName := range []string{"compose", "swarm"} {
		t.Run(orchestratorName, func(t *testing.T) {
			env := newSiteEnv(t, orchestratorName)

			// A plan loads nothing.
			upPlan, err := env.engine.PlanUp(t.Context(), env.stack, engine.UpOptions{Policy: plan.PolicyConverge})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(upPlan.String(), "2 images") {
				t.Errorf("expected the plan to load 2 images, got\n%s", upPlan)
			}
			if loadedImages := env.listLoadedImages(0); len(loadedImages) > 0 {
				t.Fatalf("expected a plan to load nothing, got %v", loadedImages)
			}
			if imageTags := env.listImageTags(); len(imageTags) > 0 {
				t.Fatalf("expected a Docker without images, got %v", imageTags)
			}

			// The first up loads each image once, though both bundles have it.
			loadedImages := env.mustUp()
			if !slices.Equal(loadedImages, []string{"gill", "server"}) {
				t.Errorf("expected the first up to load gill and server, got %v", loadedImages)
			}
			env.checkServiceOutput("api", "build 1\n")
			formerContainerID := env.getRunningContainer("api")

			// The second one has nothing to load, and restarts nothing.
			loadedImages = env.mustUp()
			if len(loadedImages) > 0 {
				t.Errorf("expected the second up to load nothing, got %v", loadedImages)
			}
			if containerID := env.getRunningContainer("api"); containerID != formerContainerID {
				t.Errorf("expected the container %s to go on, got %s", formerContainerID, containerID)
			}

			// It is the second plan of Terraform.
			changePlan, err := env.engine.PlanUp(t.Context(), env.stack, engine.UpOptions{
				Policy:        plan.PolicyOnChange,
				CheckStatuses: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(changePlan.Nodes) > 0 || len(changePlan.Notes) > 0 || len(changePlan.Warnings) > 0 {
				t.Errorf("expected an empty plan, got\n%s", changePlan)
			}

			// An image that is built again is loaded, for the bundle that has it.
			serverIndex := buildImageIndex(t, "./testdata/server", "-X main.build=2", "server")
			if err := os.RemoveAll(filepath.Join(env.folder, "nemo-test-server.oci")); err != nil {
				t.Fatal(err)
			}
			writeImageLayout(t, env.folder, "nemo-test-server", nestImageIndex(t, serverIndex))
			env.buildSiteBundle("api")
			loadedImages = env.mustUp()
			if !slices.Equal(loadedImages, []string{"server"}) {
				t.Errorf("expected an up to load the new server, got %v", loadedImages)
			}
			env.checkServiceOutput("api", "build 2\n")
			env.checkServiceOutput("web", "build 1\n")

			// The images of the bundles go with the stack. That of the first build is of
			// no bundle that is recorded.
			loadedImages = env.mustDown()
			if len(loadedImages) > 0 {
				t.Errorf("expected a down to load nothing, got %v", loadedImages)
			}
			for _, imageTag := range env.listImageTags() {
				if !strings.HasPrefix(imageTag, "nemo-test-server:") {
					t.Errorf("expected a down to remove %s", imageTag)
				}
			}
		})
	}
}

// The bundles come from two versions of nemo, each with its own installer image, and both
// images have the same repository. The upgrade of one bundle leaves the image of the other.
func TestLoadTwoInstallerImages(t *testing.T) {
	for _, orchestratorName := range []string{"compose", "swarm"} {
		t.Run(orchestratorName, func(t *testing.T) {
			env := newSiteEnv(t, orchestratorName)
			newerGillIndex := buildImageIndex(t, "../../cmd/gill", "-s -w", "cnab/app/run", "gill")
			if err := os.RemoveAll(filepath.Join(env.folder, "nemo-test-gill.oci")); err != nil {
				t.Fatal(err)
			}
			writeImageLayout(t, env.folder, "nemo-test-gill", newerGillIndex)
			env.buildSiteBundle("web")

			loadedImages := env.mustUp()
			if !slices.Equal(loadedImages, []string{"gill", "gill", "server"}) {
				t.Errorf("expected the two installer images and server to be loaded, got %v", loadedImages)
			}
			loadedImages = env.mustUp()
			if len(loadedImages) > 0 {
				t.Errorf("expected the images to stay after an up, got %v loaded again", loadedImages)
			}

			_, err := env.engine.Down(t.Context(), env.stack, engine.DownOptions{Installations: []string{"api"}, RemoveImages: true})
			if err != nil {
				t.Fatal(err)
			}
			loadedImages = env.mustUp()
			if !slices.Equal(loadedImages, []string{"gill"}) {
				t.Errorf("expected only the installer image of api to be loaded again, got %v", loadedImages)
			}
			env.mustDown()
			if imageTags := env.listImageTags(); len(imageTags) > 0 {
				t.Errorf("expected a down to remove the images, got %v", imageTags)
			}
		})
	}
}

// nestImageIndex puts an index in another, which leaves the platforms to the configs
// of the images.
func nestImageIndex(t *testing.T, imageIndex v1.ImageIndex) v1.ImageIndex {
	t.Helper()
	indexManifest, err := imageIndex.IndexManifest()
	if err != nil {
		t.Fatal(err)
	}
	innerIndex := v1.ImageIndex(empty.Index)
	for _, imageDescriptor := range indexManifest.Manifests {
		image, err := imageIndex.Image(imageDescriptor.Digest)
		if err != nil {
			t.Fatal(err)
		}
		innerIndex = mutate.AppendManifests(innerIndex, mutate.IndexAddendum{Add: image})
	}
	return mutate.AppendManifests(empty.Index, mutate.IndexAddendum{Add: innerIndex})
}

// The image of gill is removed by hand. A down needs it, and has the layout of the
// bundle no more: only an up loads it again.
func TestDownWithoutInstallerImage(t *testing.T) {
	for _, orchestratorName := range []string{"compose", "swarm"} {
		t.Run(orchestratorName, func(t *testing.T) {
			env := newSiteEnv(t, orchestratorName)
			env.mustUp()
			layoutsFolder := filepath.Join(env.folder, "out")
			if err := os.Rename(layoutsFolder, layoutsFolder+".away"); err != nil {
				t.Fatal(err)
			}
			for _, imageTag := range env.listImageTags() {
				if !strings.HasPrefix(imageTag, "nemo-test-gill:") {
					continue
				}
				if _, err := env.dockerClient.ImageRemove(t.Context(), imageTag, client.ImageRemoveOptions{}); err != nil {
					t.Fatal(err)
				}
			}

			_, err := env.engine.Down(t.Context(), env.stack, engine.DownOptions{RemoveImages: true})
			if !errors.Is(err, errdefs.ErrNotFound) {
				t.Errorf("expected not found, got %v", err)
			} else if !strings.Contains(err.Error(), "the installer image is no longer on the target") {
				t.Errorf("expected the error to say which image is not there, got %v", err)
			}
			env.getRunningContainer("api")

			if err := os.Rename(layoutsFolder+".away", layoutsFolder); err != nil {
				t.Fatal(err)
			}
			loadedImages := env.mustUp()
			if !slices.Equal(loadedImages, []string{"gill"}) {
				t.Errorf("expected an up to load gill again, got %v", loadedImages)
			}

			if err := os.RemoveAll(layoutsFolder); err != nil {
				t.Fatal(err)
			}
			loadedImages = env.mustDown()
			if len(loadedImages) > 0 {
				t.Errorf("expected a down to load nothing, got %v", loadedImages)
			}
			if imageTags := env.listImageTags(); len(imageTags) > 0 {
				t.Errorf("expected a down to remove the images, got %v", imageTags)
			}
		})
	}
}

// Another tool built the bundle: its installer finds its images by the relocation
// map.
func TestLoadImagesOfForeignBundle(t *testing.T) {
	env := newLoadEnv(t, "compose", "notes")
	writeImageLayout(t, env.folder, "nemo-test-installer", buildImageIndex(t, "./testdata/foreign", "", "cnab/app/run"))
	writeImageLayout(t, env.folder, "nemo-test-server", buildImageIndex(t, "./testdata/server", "", "server"))
	env.pushForeignBundle()

	loadedImages := env.mustUp()
	if !slices.Equal(loadedImages, []string{"installer", "server"}) {
		t.Errorf("expected installer and server to be loaded, got %v", loadedImages)
	}
	if err := os.RemoveAll(filepath.Join(env.folder, "out")); err != nil {
		t.Fatal(err)
	}
	env.mustDown()

	var printedLines []string
	for _, recordedEvent := range env.events.Events() {
		if recordedEvent.Kind == event.Log {
			printedLines = append(printedLines, recordedEvent.Text)
		}
	}
	slices.Sort(printedLines)
	expectedLines := []string{
		"install finds nemo-test-installer:1",
		"install finds nemo-test-server:1",
		"uninstall finds nemo-test-installer:1",
		"uninstall finds nemo-test-server:1",
	}
	if !slices.Equal(printedLines, expectedLines) {
		t.Errorf("expected its installer to print %q, got %q", expectedLines, printedLines)
	}
	if imageTags := env.listImageTags(); len(imageTags) > 0 {
		t.Errorf("expected a down to remove the images, got %v", imageTags)
	}
}

// pushForeignBundle writes the bundle notes in a layout, as another tool than nemo
// builds it.
func (env *loadEnv) pushForeignBundle() {
	env.t.Helper()
	bundleWriter := builtins.Plugins().Bundles(authn.NewMultiKeychain()).(bundle.Writer)
	installerImage, err := bundleWriter.ResolveImage(env.t.Context(), "oci:"+filepath.Join(env.folder, "nemo-test-installer.oci"))
	if err != nil {
		env.t.Fatal(err)
	}
	serverImage, err := bundleWriter.ResolveImage(env.t.Context(), "oci:"+filepath.Join(env.folder, "nemo-test-server.oci"))
	if err != nil {
		env.t.Fatal(err)
	}
	bundleJSON, err := json.Marshal(map[string]any{
		"schemaVersion": "1.2.0",
		"name":          "notes",
		"version":       "1.0.0",
		"invocationImages": []any{
			map[string]any{
				"imageType":     "docker",
				"image":         "nemo-test-installer:1",
				"contentDigest": installerImage.Digest,
				"size":          installerImage.Size,
				"mediaType":     installerImage.MediaType,
			},
		},
		"images": map[string]any{
			"notes": map[string]any{
				"imageType":     "docker",
				"image":         "nemo-test-server:1",
				"contentDigest": serverImage.Digest,
				"size":          serverImage.Size,
				"mediaType":     serverImage.MediaType,
				"description":   "notes",
			},
		},
		"requiredExtensions": []any{"io.cnab.docker"},
		"custom": map[string]any{
			"io.cnab.docker": map[string]any{},
		},
	})
	if err != nil {
		env.t.Fatal(err)
	}
	imageAddresses := map[string]string{
		"nemo-test-installer:1": installerImage.Address,
		"nemo-test-server:1":    serverImage.Address,
	}
	_, err = bundleWriter.Push(env.t.Context(), bundleJSON, imageAddresses, "oci:"+filepath.Join(env.folder, "out", "notes.oci"))
	if err != nil {
		env.t.Fatal(err)
	}
}
