package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/random"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/bundle/oci"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/event"
)

const databaseCompose = `x-nemo-bundle:
  name: database
  outputs:
    url: {value: "postgres://database:${PORT:-5432}"}
services:
  store: {image: "store:dev"}
`

// newRegistryEnv returns a test environment that reads and writes real bundles,
// with a registry in memory and the image layouts of a build in its folder. It
// also returns the host of the registry.
func newRegistryEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	env := newTestEnv(t)
	env.bundleFactory = oci.Open
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(server.Close)
	for _, name := range []string{"gill", "server", "store"} {
		writeImageLayout(t, filepath.Join(env.dir, name+".oci"))
	}
	host := strings.TrimPrefix(server.URL, "http://")
	env.writeFile("database.yaml", databaseCompose)
	env.writeFile("api.yaml", `x-nemo-bundle:
  name: api
  version: 1.4.0
  dependencies:
    requires:
      db: {bundle: `+host+`/shop/database, version: {ranges: [">=16"]}}
  parameters:
    db-url: {source: {dependency: db, output: url}}
services:
  server:
    image: server:dev
    environment: {DB_URL: "${DB_URL}", LOG_LEVEL: "${LOG_LEVEL:-warn}"}
    secrets: [tls-key]
secrets:
  tls-key: {environment: TLS_KEY}
`)
	t.Chdir(env.dir)
	t.Setenv("NEMO_INSTALLER", "oci:gill.oci")
	return env, host
}

func writeImageLayout(t *testing.T, path string) {
	t.Helper()
	image, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	imageLayout, err := layout.Write(path, empty.Index)
	if err != nil {
		t.Fatal(err)
	}
	if err := imageLayout.AppendImage(image); err != nil {
		t.Fatal(err)
	}
}

var digestRegexp = regexp.MustCompile(`@sha256:[0-9a-f]{64}`)

// The help of each command that takes a bundle has the same forms of address, and nemo reads
// all of them.
func TestBundleAddressForms(t *testing.T) {
	env, host := newRegistryEnv(t)
	for _, args := range [][]string{
		{"bundle", "inspect", "--help"},
		{"bundle", "copy", "--help"},
		{"installation", "install", "--help"},
		{"installation", "upgrade", "--help"},
	} {
		assertContains(t, env.mustRun(args...).stdout, command.BundleAddressForms)
	}

	buildArgs := []string{"bundle", "build", "-f", "database.yaml", "--version", "16.2.0", "--image", "store:dev=oci:store.oci", "-o"}
	env.mustRun(append(buildArgs, "docker://"+host+"/shop/database")...)
	env.mustRun(append(buildArgs, "oci:out/database.oci")...)
	env.mustRun(append(buildArgs, "database.json")...)
	env.driver.RegisterProgram(host+"/shop/database", succeedInstaller)
	// A missing file is not looked for in a registry.
	env.mustFail("missing.json: this file does not exist", "bundle", "inspect", "missing.json")

	const layoutError = "the target pulls the images of the bundle, but they are only in oci:"
	tests := []struct {
		stackName string
		address   string
		// expectedInstallError is empty if the bundle can be installed. The others are read,
		// but their images are only on this computer.
		expectedInstallError string
	}{
		{stackName: "registry", address: "docker://" + host + "/shop/database:16.2.0"},
		{stackName: "without-prefix", address: host + "/shop/database:16.2.0"},
		{stackName: "layout", address: "oci:out/database.oci", expectedInstallError: layoutError},
		{stackName: "layout-with-tag", address: "oci:out/database.oci:16.2.0", expectedInstallError: layoutError},
		{stackName: "file", address: "database.json", expectedInstallError: "the installer could not start: image gill@sha256:"},
	}
	for _, tc := range tests {
		t.Run(tc.stackName, func(t *testing.T) {
			inspectArgs := []string{"bundle", "inspect", tc.address}
			inspectResult := env.runCommand(inspectArgs...)
			assertSucceeded(t, inspectArgs, inspectResult)
			assertContains(t, inspectResult.stdout, "Version:    16.2.0")

			installArgs := []string{"installation", "install", "database", "--bundle", tc.address, "--stack", tc.stackName, "--orchestrator", "compose"}
			installResult := env.runCommand(installArgs...)
			if tc.expectedInstallError == "" {
				assertSucceeded(t, installArgs, installResult)
				return
			}
			assertFailed(t, installArgs, installResult, tc.expectedInstallError)
		})
	}
}

func TestBundleBuildCopyAndUp(t *testing.T) {
	env, host := newRegistryEnv(t)
	build := env.mustRun("bundle", "build", "-f", "database.yaml", "--version", "16.2.0", "--image", "store:dev=oci:store.oci", "-o", "oci:out/database.oci")
	layoutPath := filepath.Join(env.dir, "out", "database.oci")
	if address := digestRegexp.ReplaceAllString(build.stdout, "@DIGEST"); address != "oci:"+layoutPath+":16.2.0@DIGEST\n" {
		t.Errorf("expected the address of the layout, got %s", address)
	}

	copied := env.mustRun("bundle", "copy", "oci:out/database.oci", "docker://"+host+"/shop/database")
	if expected := "docker://" + host + "/shop/database:16.2.0" + digestRegexp.FindString(build.stdout) + "\n"; copied.stdout != expected {
		t.Errorf("expected %q, got %q", expected, copied.stdout)
	}
	assertContains(t, build.stderr+copied.stderr, "pushing bundle oci:out/database.oci\n", "copying bundle oci:"+layoutPath+"\n")
	assertNotContains(t, build.stderr, " : ")
	env.mustRun("bundle", "build", "-f", "api.yaml", "--image", "server:dev=oci:server.oci", "-o", "docker://"+host+"/shop/api")

	env.driver.RegisterProgram(host+"/shop/database", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Outputs: map[string][]byte{
			"url":    []byte("postgres://database:5432"),
			"status": []byte(`{"status":"Ready"}`),
		}}
	})
	env.driver.RegisterProgram(host+"/shop/api", succeedInstaller)
	replacer := strings.NewReplacer(
		"registry.example.com", host,
		"    parameters: {log-level: info}\n"+webYAML, "",
	)
	shopFile := env.writeFile("shop.yaml", replacer.Replace(shopYAML))
	dryRun := env.mustRun("up", "-f", shopFile, "--dry-run")
	assertContains(t, dryRun.stdout, "database              install\n", "api                   install\n")

	env.mustRun("up", "-f", shopFile)
	if actions := env.modifyingActions(); !slices.Equal(actions, []string{"install database", "install api"}) {
		t.Fatalf("expected database then api, got %v", actions)
	}
	apiOperation := env.driver.Operations()[len(env.driver.Operations())-1]
	environment := apiOperation.Environment
	if environment["DB_URL"] != "postgres://database:5432" ||
		environment["LOG_LEVEL"] != "warn" ||
		environment["TLS_KEY"] != "s3cr3t-tls" ||
		environment["NEMO_ORCHESTRATOR"] != "swarm" ||
		environment["NEMO_CONTRACT"] != "2" {
		t.Errorf("unexpected environment of api: %v", environment)
	}

	var relocation map[string]string
	if err := json.Unmarshal(apiOperation.Files["/cnab/app/relocation-mapping.json"], &relocation); err != nil {
		t.Fatal(err)
	}
	if len(relocation) != 2 || !strings.HasPrefix(relocation["server:dev"], host+"/shop/api@sha256:") || relocation["gill:latest"] != apiOperation.Image {
		t.Errorf("expected the images in the registry, got %v with installer %s", relocation, apiOperation.Image)
	}
	assertContains(t, env.mustRun("bundle", "inspect", host+"/shop/api:1.4.0").stdout, "Installer:  "+host+"/shop/api@sha256:", "log-level", "db          "+host+"/shop/database  >=16")
}

func TestUpBundleFromLayout(t *testing.T) {
	env, _ := newRegistryEnv(t)
	env.mustRun("bundle", "build", "-f", "database.yaml", "--version", "16.2.0", "--image", "store:dev=oci:store.oci", "-o", "oci:out/database.oci")
	layoutAddress := "oci:" + filepath.Join(env.dir, "out", "database.oci")

	// A target cannot pull from the disk of the user.
	shopFile := env.writeFile("shop.yaml", "schemaVersion: 1\nname: shop\nremote: oci:out/{{ .Component }}.oci\ntarget: {orchestrator: swarm}\ninstallations: [{name: database, bundle: {version: 16.2.0}}]\n")
	expectedError := "database: the target pulls the images of the bundle, but they are only in " + layoutAddress + "\n  Set target.images to load, so that nemo loads the images. Or copy the bundle to a registry that the target can pull from, with nemo bundle copy.\n  To copy the bundle: nemo bundle copy " + layoutAddress + " docker://REGISTRY/REPOSITORY"
	env.mustFail(expectedError, "up", "-f", shopFile, "--dry-run")
	env.mustFail(expectedError, "up", "-f", shopFile)
	if actions := env.modifyingActions(); len(actions) > 0 {
		t.Errorf("expected no action, got %v", actions)
	}
	assertContains(t, env.mustRun("bundle", "inspect", layoutAddress).stdout, "Name:       database", "store  "+layoutAddress+"@sha256:")

	// With target.images: load, nemo loads them on the target.
	env.writeFile("shop.yaml", "schemaVersion: 1\nname: shop\nremote: oci:out/{{ .Component }}.oci\ntarget: {orchestrator: swarm, images: load}\ninstallations: [{name: database, bundle: {version: 16.2.0}}]\n")
	assertContains(t, env.mustRun("up", "-f", shopFile, "--dry-run").stdout, "  2 images ", "load", "the target does not have them", "  database ")
	env.driver.RegisterProgram("gill", succeedInstaller)
	firstUp := env.mustRun("up", "-f", shopFile).stderr
	secondUp := env.mustRun("up", "-f", shopFile).stderr
	assertContains(t, firstUp, "shop: load 2 images that the target does not have", " image gill: loading\n", " image store: loaded\n")
	if strings.Contains(secondUp, "load") {
		t.Errorf("expected the second up to load nothing, got\n%s", secondUp)
	}
}

func TestBundleBuildBundleJSON(t *testing.T) {
	env, _ := newRegistryEnv(t)
	build := []string{"bundle", "build", "-f", "database.yaml", "--version", "16.2.0", "--image", "store:dev=oci:store.oci"}
	for _, outputFlags := range [][]string{nil, {"-o", "bundle.json"}} {
		result := env.mustRun(append(build, outputFlags...)...)
		if result.stdout != "bundle.json\n" || result.stderr != "" {
			t.Errorf("expected bundle.json and an empty stderr, got %s and %s", result.stdout, result.stderr)
		}
	}
	assertContains(t, env.mustRun("bundle", "inspect", "bundle.json").stdout, "Version:    16.2.0", "gill@sha256:", "port          string", "url     string")

	result := env.mustRun(append(build, "-o", "oci:out/database.oci", "--format", "json")...)
	var built struct {
		Name    string
		Version string
		Address string
	}
	err := json.Unmarshal([]byte(result.stdout), &built)
	if err != nil || built.Name != "database" || built.Version != "16.2.0" || !digestRegexp.MatchString(built.Address) {
		t.Errorf("expected the name, version and address of database, got %s, %v", result.stdout, err)
	}
}

// newFullRegistry returns a registry that has no room for an upload.
func newFullRegistry() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Error(w, "no space left on device", http.StatusInsufficientStorage)
			return
		}
		if r.URL.Path != "/v2/" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// A release script relies on the exit code and on stdout.
func TestBundleBuildAndCopyErrors(t *testing.T) {
	env, host := newRegistryEnv(t)
	fullRegistry := newFullRegistry()
	defer fullRegistry.Close()
	fullHost := strings.TrimPrefix(fullRegistry.URL, "http://")
	imageFlags := []string{"--image", "store:dev=oci:store.oci", "--version", "16.2.0"}
	env.mustRun(append([]string{"bundle", "build", "-f", "database.yaml", "-o", "oci:out/database.oci"}, imageFlags...)...)

	tests := []struct {
		name          string
		args          []string
		expectedError string
	}{
		{
			name:          "copy without destination",
			args:          []string{"bundle", "copy", "oci:out/database.oci"},
			expectedError: "wrong number of arguments for \"nemo bundle copy\": expected SOURCE DESTINATION, see nemo bundle copy --help",
		},
		{
			name:          "copy of a missing layout",
			args:          []string{"bundle", "copy", "oci:nowhere.oci", "docker://" + host + "/shop/database"},
			expectedError: "oci:" + filepath.Join(env.dir, "nowhere.oci") + ": ",
		},
		{
			name:          "copy to a full registry",
			args:          []string{"bundle", "copy", "oci:out/database.oci", "docker://" + fullHost + "/shop/database"},
			expectedError: "no space left on device",
		},
		{
			name:          "build without compose file",
			args:          []string{"bundle", "build"},
			expectedError: "a compose file is required: give each one with -f FILE",
		},
		{
			name:          "build with an argument",
			args:          []string{"bundle", "build", "database.yaml"},
			expectedError: "wrong number of arguments for \"nemo bundle build\": expected no argument",
		},
		{
			name:          "missing compose file",
			args:          []string{"bundle", "build", "-f", "C"},
			expectedError: "open C: " + syscall.ENOENT.Error(),
		},
		{
			name:          "image flag without source",
			args:          []string{"bundle", "build", "-f", "database.yaml", "--image", "store:dev"},
			expectedError: "invalid --image store:dev: expected NAME=docker://REFERENCE or NAME=oci:PATH",
		},
		{
			name:          "image not given",
			args:          []string{"bundle", "build", "-f", "database.yaml", "--version", "16.2.0"},
			expectedError: "services.store.image: the address of image store:dev is required: give it with --image store:dev=docker://REFERENCE or --image store:dev=oci:PATH",
		},
		{
			name:          "installer not in the registry",
			args:          append([]string{"bundle", "build", "-f", "database.yaml", "--installer", "docker://" + host + "/gill:1"}, imageFlags...),
			expectedError: "installer: docker://" + host + "/gill:1: not found in the registry",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := env.runCommand(tc.args...)
			assertFailed(t, tc.args, result, tc.expectedError)
			if result.stdout != "" {
				t.Errorf("expected an empty stdout, got %s", result.stdout)
			}
		})
	}

	if err := os.Unsetenv("NEMO_INSTALLER"); err != nil {
		t.Fatal(err)
	}
	assertContains(t, env.mustRun("bundle", "build", "--help").stdout, `"docker://ghcr.io/sntns/gill:`+nemoVersion+`"`)
}
