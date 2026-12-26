//go:build integration

package builtins_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cnabio/cnab-to-oci/remotes"
	"github.com/distribution/reference"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

// These tests run a registry:3 on the Docker of DOCKER_HOST, on the port
// NEMO_REGISTRY_PORT of localhost, 5000 by default: nemo here, and that Docker,
// both reach it there.

const (
	registryUser     = "shop"
	registryPassword = "s3cr3t-of-shop"
	// registryPasswordFile is what htpasswd -nbB gives for that user.
	registryPasswordFile = "shop:$2y$05$Eih.5rwsuwJUfOfy7qzF3.FAX3Qw5zipHJiPk09oXEgNzEBbU5TEm\n"
)

const databaseYAML = `x-nemo-bundle:
  name: database
  version: 16.2.0
  outputs:
    url: {value: "postgres://database:${PORT:-5432}"}
services:
  store: {image: "store:dev", volumes: ["data:/data"]}
volumes:
  data: {x-nemo-volume: {type: data}}
`

const apiYAML = `x-nemo-bundle:
  name: api
  dependencies:
    requires:
      db: {bundle: "HOST/shop/database", version: {ranges: [">=16 <17"]}}
  parameters:
    database-url: {source: {dependency: db, output: url}}
services:
  server: {image: "server:dev", environment: {DATABASE_URL: "${DATABASE_URL}"}, secrets: [key]}
  migrate: {image: "store:dev"}
secrets:
  key: {environment: API_KEY}
`

// singleLogin is a keychain that has the login of one registry.
type singleLogin struct {
	registryHost string
	user         string
	password     string
}

func (login singleLogin) Resolve(resource authn.Resource) (authn.Authenticator, error) {
	if resource.RegistryStr() != login.registryHost {
		return authn.Anonymous, nil
	}
	return authn.FromConfig(authn.AuthConfig{
		Username: login.user,
		Password: login.password,
	}), nil
}

// registryEnv is a registry, with an engine that has nemo's own plugins, but for a
// target that is a fake.
type registryEnv struct {
	t            *testing.T
	dockerClient *client.Client
	// registryHost is the name of the registry: localhost:5000.
	registryHost string
	// folder has the compose files of the bundles, and the layouts of their images.
	folder string
	// imageDigests are those of the images gill, store and server.
	imageDigests map[string]string
	engine       *engine.Engine
	events       event.Recorder
}

// newRegistryEnv starts a registry. A private one asks for the login of
// registryUser, which the engine has.
func newRegistryEnv(t *testing.T, isPrivate bool) *registryEnv {
	t.Helper()
	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	env := &registryEnv{
		t:            t,
		dockerClient: dockerClient,
		folder:       t.TempDir(),
		imageDigests: map[string]string{},
	}
	env.startRegistry(isPrivate)

	installerIndex := buildImageIndex(t, "./testdata/installer", "", "cnab/app/run")
	for _, imageName := range []string{"gill", "store", "server"} {
		env.imageDigests[imageName] = writeImageLayout(t, env.folder, imageName, installerIndex)
	}
	env.writeFile("database.yaml", databaseYAML)
	env.writeFile("api.yaml", strings.ReplaceAll(apiYAML, "HOST", env.registryHost))

	keychain := authn.NewMultiKeychain()
	if isPrivate {
		keychain = singleLogin{
			registryHost: env.registryHost,
			user:         registryUser,
			password:     registryPassword,
		}
	}
	env.engine = env.newEngine(keychain)
	return env
}

func (env *registryEnv) startRegistry(isPrivate bool) {
	env.t.Helper()
	port := os.Getenv("NEMO_REGISTRY_PORT")
	if port == "" {
		port = "5000"
	}
	env.registryHost = "localhost:" + port

	variables := []string{"OTEL_TRACES_EXPORTER=none"}
	if isPrivate {
		variables = append(variables,
			"REGISTRY_AUTH=htpasswd",
			"REGISTRY_AUTH_HTPASSWD_REALM=shop",
			"REGISTRY_AUTH_HTPASSWD_PATH=/htpasswd",
		)
	}
	createdContainer, err := env.dockerClient.ContainerCreate(env.t.Context(), client.ContainerCreateOptions{
		Name: "nemo-test-registry",
		Config: &container.Config{
			Image: "registry:3",
			Env:   variables,
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				network.MustParsePort("5000/tcp"): []network.PortBinding{
					{HostIP: netip.IPv4Unspecified(), HostPort: port},
				},
			},
		},
	})
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() {
		_, err := env.dockerClient.ContainerRemove(context.Background(), createdContainer.ID, client.ContainerRemoveOptions{
			Force:         true,
			RemoveVolumes: true,
		})
		if err != nil {
			env.t.Error(err)
		}
	})

	var archiveContent bytes.Buffer
	archive := tar.NewWriter(&archiveContent)
	header := &tar.Header{
		Name: "htpasswd",
		Mode: 0o644,
		Size: int64(len(registryPasswordFile)),
	}
	if err := archive.WriteHeader(header); err != nil {
		env.t.Fatal(err)
	}
	if _, err := io.WriteString(archive, registryPasswordFile); err != nil {
		env.t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		env.t.Fatal(err)
	}
	_, err = env.dockerClient.CopyToContainer(env.t.Context(), createdContainer.ID, client.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         &archiveContent,
	})
	if err != nil {
		env.t.Fatal(err)
	}
	_, err = env.dockerClient.ContainerStart(env.t.Context(), createdContainer.ID, client.ContainerStartOptions{})
	if err != nil {
		env.t.Fatal(err)
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		response, err := http.Get("http://" + env.registryHost + "/v2/")
		if err == nil {
			response.Body.Close()
			return
		}
		if time.Now().After(deadline) {
			env.t.Fatalf("the registry does not answer: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (env *registryEnv) newEngine(keychain authn.Keychain) *engine.Engine {
	env.t.Helper()
	fakeTarget := orchestratortest.NewFakeTarget(target.Identity{Kind: "compose", ID: "engine-1"})
	plugins := builtins.Plugins()
	plugins.Orchestrators = orchestrator.Factories{"compose": fakeTarget.Open}
	plugins.Keychain = keychain
	createdEngine, err := engine.New(
		engine.WithPlugins(plugins),
		engine.WithHome(env.t.TempDir()),
		engine.WithEvents(&env.events),
	)
	if err != nil {
		env.t.Fatal(err)
	}
	return createdEngine
}

func (env *registryEnv) writeFile(fileName, content string) {
	env.t.Helper()
	if err := os.WriteFile(filepath.Join(env.folder, fileName), []byte(content), 0o600); err != nil {
		env.t.Fatal(err)
	}
}

// formatRepository returns the address of the repository of a bundle.
func (env *registryEnv) formatRepository(bundleName string) string {
	return "docker://" + env.registryHost + "/shop/" + bundleName
}

// buildAPI builds the bundle api, version 1.4.0.
func (env *registryEnv) buildAPI(destination string) *engine.BuiltBundle {
	env.t.Helper()
	builtBundle, err := env.engine.BuildBundle(env.t.Context(), engine.BuildOptions{
		Files:   []string{filepath.Join(env.folder, "api.yaml")},
		Version: "1.4.0",
		Images: map[string]string{
			"server:dev": "oci:" + filepath.Join(env.folder, "server.oci"),
			"store:dev":  "oci:" + filepath.Join(env.folder, "store.oci"),
		},
		InstallerImage: "oci:" + filepath.Join(env.folder, "gill.oci"),
		Destination:    destination,
	})
	if err != nil {
		env.t.Fatal(err)
	}
	return builtBundle
}

// publishDatabase builds the bundle database in the registry. Its version is that of
// its compose file, 16.2.0, unless one is given.
func (env *registryEnv) publishDatabase(version string) *engine.BuiltBundle {
	env.t.Helper()
	builtBundle, err := env.engine.BuildBundle(env.t.Context(), engine.BuildOptions{
		Files:          []string{filepath.Join(env.folder, "database.yaml")},
		Version:        version,
		Images:         map[string]string{"store:dev": "oci:" + filepath.Join(env.folder, "store.oci")},
		InstallerImage: "oci:" + filepath.Join(env.folder, "gill.oci"),
		Destination:    env.formatRepository("database"),
	})
	if err != nil {
		env.t.Fatal(err)
	}
	return builtBundle
}

func (env *registryEnv) newShopStack() engine.Stack {
	env.t.Helper()
	stackManifest, err := manifest.Decode(fmt.Appendf(nil, `
schemaVersion: 1
name: nemo-test-bundles
remote: docker://%s/shop/{{ .Component }}:{{ .Version }}
target: {orchestrator: compose, volumes: {data: {driver: local}}}
credentials: [{name: api-key, source: {value: abc}}]
installations:
  - {name: api, bundle: {version: 1.4.0}}
  - {name: database, bundle: {version: 16.2.0}, parameters: {port: 6432}}
`, env.registryHost), env.folder)
	if err != nil {
		env.t.Fatal(err)
	}
	return engine.Stack{Manifest: stackManifest}
}

// getDigest returns the digest of an address: that after its @.
func getDigest(address string) string {
	_, digest, _ := strings.Cut(address, "@")
	return digest
}

// A pipeline builds a bundle on its disk, and copies it to the registry.
func TestCopyBundle(t *testing.T) {
	env := newRegistryEnv(t, false)
	builtBundle := env.buildAPI("oci:" + filepath.Join(env.folder, "out", "api.oci"))

	publishedAddress, err := env.engine.CopyBundle(t.Context(), builtBundle.Address, env.formatRepository("api"), engine.CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectedAddress := env.formatRepository("api") + ":1.4.0@" + getDigest(builtBundle.Address)
	if publishedAddress != expectedAddress {
		t.Errorf("expected it to be published at %s, got %s", expectedAddress, publishedAddress)
	}

	bundleSource := builtins.Plugins().Bundles(authn.NewMultiKeychain())
	pulledBundle, err := bundleSource.Pull(t.Context(), env.formatRepository("api")+":1.4.0", "")
	if err != nil {
		t.Fatal(err)
	}
	if string(pulledBundle.JSON) != string(builtBundle.JSON) {
		t.Errorf("expected the bundle.json\n%s\ngot\n%s", builtBundle.JSON, pulledBundle.JSON)
	}
	if pulledBundle.Digest != getDigest(builtBundle.Address) {
		t.Errorf("expected the digest %s, got %s", getDigest(builtBundle.Address), pulledBundle.Digest)
	}
	// An image is known by the index of its platforms.
	expectedImages := map[string]string{
		"gill:latest": env.registryHost + "/shop/api@" + env.imageDigests["gill"],
		"server:dev":  env.registryHost + "/shop/api@" + env.imageDigests["server"],
		"store:dev":   env.registryHost + "/shop/api@" + env.imageDigests["store"],
	}
	for imageName, expectedImage := range expectedImages {
		if pulledBundle.Images[imageName] != expectedImage {
			t.Errorf("expected %s at %s, got %s", imageName, expectedImage, pulledBundle.Images[imageName])
		}
	}

	copiedAddress, err := env.engine.CopyBundle(t.Context(), publishedAddress, "oci:"+filepath.Join(env.folder, "usb", "api.oci"), engine.CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if getDigest(copiedAddress) != pulledBundle.Digest {
		t.Errorf("expected the digest %s once it is copied to a disk, got %s", pulledBundle.Digest, copiedAddress)
	}
}

// A version is published again, with something else in it. Who knows the digest of
// the former one still reads it.
func TestPullRepublishedBundle(t *testing.T) {
	env := newRegistryEnv(t, false)
	formerBundle := env.buildAPI(env.formatRepository("api"))
	env.writeFile("api.yaml", strings.ReplaceAll(apiYAML, "HOST", env.registryHost)+"x-build: 2\n")
	newBundle := env.buildAPI(env.formatRepository("api"))
	if newBundle.Address == formerBundle.Address {
		t.Fatalf("expected another digest, got %s twice", newBundle.Address)
	}

	testCases := []struct {
		name           string
		digest         string
		expectedDigest string
	}{
		{
			name:           "by its tag",
			digest:         "",
			expectedDigest: getDigest(newBundle.Address),
		},
		{
			name:           "by its former digest",
			digest:         getDigest(formerBundle.Address),
			expectedDigest: getDigest(formerBundle.Address),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bundleSource := builtins.Plugins().Bundles(authn.NewMultiKeychain())
			pulledBundle, err := bundleSource.Pull(t.Context(), env.formatRepository("api")+":1.4.0", testCase.digest)
			if err != nil {
				t.Fatal(err)
			}
			if pulledBundle.Digest != testCase.expectedDigest {
				t.Errorf("expected the digest %s, got %s", testCase.expectedDigest, pulledBundle.Digest)
			}
		})
	}
}

func TestPullMissingBundle(t *testing.T) {
	env := newRegistryEnv(t, false)
	env.buildAPI(env.formatRepository("api"))

	testCases := []struct {
		name    string
		address string
	}{
		{
			name:    "no such version",
			address: env.formatRepository("api") + ":9.9.9",
		},
		{
			name:    "no such repository",
			address: env.formatRepository("apy") + ":1.4.0",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bundleSource := builtins.Plugins().Bundles(authn.NewMultiKeychain())
			_, err := bundleSource.Pull(t.Context(), testCase.address, "")
			if !errors.Is(err, errdefs.ErrNotFound) {
				t.Fatalf("expected not found, got %v", err)
			}
			if !strings.Contains(err.Error(), "not found in the registry") {
				t.Errorf("expected the error to say who does not have it, got %v", err)
			}
		})
	}
}

func TestListTags(t *testing.T) {
	env := newRegistryEnv(t, false)
	env.publishDatabase("")
	env.publishDatabase("16.10.0")

	tags, err := env.engine.ListTags(t.Context(), env.registryHost+"/shop/database")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tags, []string{"16.10.0", "16.2.0"}) {
		t.Errorf("expected the two versions, got %v", tags)
	}

	_, err = env.engine.ListTags(t.Context(), env.registryHost+"/shop/apy")
	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("expected not found for a repository that is not there, got %v", err)
	}
}

// Porter reads bundles with cnab-to-oci.
func TestReadBundleWithPorter(t *testing.T) {
	env := newRegistryEnv(t, false)
	builtBundle := env.publishDatabase("")
	bundleReference, err := reference.ParseNormalizedNamed(strings.TrimPrefix(builtBundle.Address, "docker://"))
	if err != nil {
		t.Fatal(err)
	}

	readBundle, _, readDigest, err := remotes.Pull(t.Context(), bundleReference, remotes.CreateResolver(configfile.New("")))
	if err != nil {
		t.Fatal(err)
	}
	if readBundle.Name != "database" {
		t.Errorf("expected the bundle database, got %s", readBundle.Name)
	}
	if readDigest.String() != getDigest(builtBundle.Address) {
		t.Errorf("expected the digest %s, got %s", getDigest(builtBundle.Address), readDigest)
	}
}

func TestUpFromRegistry(t *testing.T) {
	env := newRegistryEnv(t, false)
	builtBundle := env.buildAPI("oci:" + filepath.Join(env.folder, "out", "api.oci"))
	if _, err := env.engine.CopyBundle(t.Context(), builtBundle.Address, env.formatRepository("api"), engine.CopyOptions{}); err != nil {
		t.Fatal(err)
	}
	env.writeFile("api.yaml", strings.ReplaceAll(apiYAML, "HOST", env.registryHost)+"x-build: 2\n")
	env.buildAPI(env.formatRepository("api"))
	env.publishDatabase("")
	env.publishDatabase("16.10.0")

	env.checkUp()
}

// nemo reads the bundles with the login of its keychain, and gives it to the Docker
// that pulls the images.
func TestUpFromPrivateRegistry(t *testing.T) {
	env := newRegistryEnv(t, true)
	env.buildAPI(env.formatRepository("api"))
	env.publishDatabase("")

	tags, err := env.engine.ListTags(t.Context(), env.registryHost+"/shop/api")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tags, []string{"1.4.0"}) {
		t.Errorf("expected the tag 1.4.0, got %v", tags)
	}
	env.checkUp()
}

func TestPlanUpFromPrivateRegistryWithWrongLogin(t *testing.T) {
	env := newRegistryEnv(t, true)
	env.buildAPI(env.formatRepository("api"))
	env.publishDatabase("")

	testCases := []struct {
		name     string
		keychain authn.Keychain
	}{
		{
			name:     "no login",
			keychain: authn.NewMultiKeychain(),
		},
		{
			name: "a wrong password",
			keychain: singleLogin{
				registryHost: env.registryHost,
				user:         registryUser,
				password:     "guessed",
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := env.newEngine(testCase.keychain).PlanUp(t.Context(), env.newShopStack(), engine.UpOptions{Policy: plan.PolicyConverge})
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Fatalf("expected a precondition that is not met, got %v", err)
			}
			if !strings.Contains(err.Error(), "docker login "+env.registryHost) {
				t.Errorf("expected the error to say how to log in, got %v", err)
			}
		})
	}
}

// checkUp brings the shop up from the registry: a Docker pulls the installers from
// where the bundles say that they are.
func (env *registryEnv) checkUp() {
	env.t.Helper()
	upPlan, err := env.engine.PlanUp(env.t.Context(), env.newShopStack(), engine.UpOptions{Policy: plan.PolicyConverge})
	if err != nil {
		env.t.Fatal(err)
	}
	databaseNode, _ := upPlan.Node(plan.NodeID(plan.KindInstallation, "database"))
	if databaseNode.Action != plan.ActionInstall {
		env.t.Errorf("expected the plan to install database, got %s", upPlan)
	}
	if databaseNode.Bundle.Address != env.formatRepository("database")+":16.2.0" {
		env.t.Errorf("expected database 16.2.0 of the registry, got %s", databaseNode.Bundle.Address)
	}

	env.t.Cleanup(func() {
		for _, bundleName := range []string{"api", "database"} {
			installerImage := env.registryHost + "/shop/" + bundleName + "@" + env.imageDigests["gill"]
			_, err := env.dockerClient.ImageRemove(context.Background(), installerImage, client.ImageRemoveOptions{Force: true})
			if err != nil {
				env.t.Error(err)
			}
		}
	})
	if _, err := env.engine.Up(env.t.Context(), env.newShopStack(), engine.UpOptions{Policy: plan.PolicyConverge}); err != nil {
		env.t.Fatal(err)
	}

	var printedLines []string
	for _, recordedEvent := range env.events.Events() {
		if recordedEvent.Kind == event.Log {
			printedLines = append(printedLines, recordedEvent.Text)
		}
	}
	expectedLines := []string{
		"install database 16.2.0  ",
		"install api 1.4.0 database 6432",
	}
	if !slices.Equal(printedLines, expectedLines) {
		env.t.Errorf("expected the installers to print %q, got %q", expectedLines, printedLines)
	}
}
