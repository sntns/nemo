package manifest_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// nemo stores the manifest of a stack in its home: each path must still be that of the
// file it was written in.
func TestEncodeManifestReadFromAnotherFolder(t *testing.T) {
	// Given a manifest in a file
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "web.yaml"), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestFile := filepath.Join(folder, "shop.yaml")
	if err := os.WriteFile(manifestFile, []byte(`schemaVersion: 1
name: shop
records: ./state
remote: oci:./bundles/{{ .Component }}
target:
  orchestrator: kubernetes
  kubernetes:
    kubeconfig: {path: kube/config}
parameters:
  payment-key: {path: payment.key}
credentials:
  - {name: tls-key, source: {path: tls.key}}
installations:
  - {name: web, bundle: {version: 1.4.0}, override: {file: web.yaml}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedManifest, err := manifest.Load(manifestFile)
	if err != nil {
		t.Fatal(err)
	}

	// When it is encoded, then decoded in another folder
	encodedManifest, err := loadedManifest.Encode()
	if err != nil {
		t.Fatal(err)
	}
	storedManifest, err := manifest.Decode(encodedManifest, t.TempDir())
	if err != nil {
		t.Fatalf("%v\n%s", err, encodedManifest)
	}

	// Then its paths are in the first folder
	expectedRecords := filepath.Join(folder, "state")
	if storedManifest.RecordsLocation() != expectedRecords {
		t.Errorf("expected records in %s, got %s", expectedRecords, storedManifest.RecordsLocation())
	}
	expectedSettings := `{"kubeconfig":{"path":` + strconv.Quote(filepath.Join(folder, "kube", "config")) + `}}`
	settings := string(storedManifest.Target.Settings["kubernetes"])
	if settings != expectedSettings {
		t.Errorf("expected kubernetes settings %s, got %s", expectedSettings, settings)
	}

	// And the rest is the same
	storedManifest.BaseDirectory = loadedManifest.BaseDirectory
	storedManifest.File = loadedManifest.File
	storedManifest.Records = loadedManifest.Records
	storedManifest.Target.Settings = loadedManifest.Target.Settings
	if !reflect.DeepEqual(storedManifest, loadedManifest) {
		t.Errorf("expected manifest %+v, got %+v", loadedManifest, storedManifest)
	}
}

func TestEncodeManifestPaths(t *testing.T) {
	t.Setenv("HOME", "/home/ana")
	decodedManifest, err := manifest.Decode([]byte(`schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  host: tcp://vm1:2376
  tls: {ca: {path: tls/ca}, cert: {path: tls/cert}, key: {path: tls/key}}
installer:
  driver: kubernetes
  kubernetes:
    kubeconfig: {path: kubeconfig}
    mounts: [{path: /run/secrets, name: token}, {path: ./own, name: cache}]
parameters:
  shared-parameter: {path: shared-parameter}
credentials:
  - {name: shared-credential, source: {path: shared-credential}}
  - {name: home, source: {path: $HOME/home}}
installations:
  - name: api
    bundle: {file: api.json}
    parameters: {own: {path: own-parameter}, replicas: 3, public: true}
    credentials: [{name: own, source: {path: own-credential}}]
  - name: cache
    external: {outputs: {url: {path: cache-url}}}
`), "/srv/shop")
	if err != nil {
		t.Fatal(err)
	}

	encodedManifest, err := decodedManifest.Encode()
	if err != nil {
		t.Fatal(err)
	}

	document := formatUnixPaths(t, string(encodedManifest))
	for _, fileName := range []string{
		"tls/ca",
		"tls/cert",
		"tls/key",
		"kubeconfig",
		"shared-parameter",
		"shared-credential",
		"api.json",
		"own-parameter",
		"own-credential",
		"cache-url",
	} {
		if !strings.Contains(document, ": /srv/shop/"+fileName+"\n") {
			t.Errorf("expected %s in the folder of the manifest", fileName)
		}
	}
	// A path of a mount is in the installer, not on this disk.
	for _, unchangedText := range []string{
		"path: $HOME/home\n",
		"path: ./own\n",
		"replicas: \"3\"\n",
		"public: \"true\"\n",
	} {
		if !strings.Contains(string(encodedManifest), unchangedText) {
			t.Errorf("expected %q unchanged", unchangedText)
		}
	}
	if t.Failed() {
		t.Logf("%s", encodedManifest)
	}
}

// Remote is a path if it does not start with docker:// or oci:.
func TestEncodeManifestRemotePath(t *testing.T) {
	stackManifest, err := manifest.Decode([]byte("schemaVersion: 1\nname: shop\nremote: bundles/{{.Component}}/bundle.json\ninstallations: [{name: api, bundle: {version: 1.4.0}}]\n"), "/srv/shop")
	if err != nil {
		t.Fatal(err)
	}
	data, err := stackManifest.Encode()
	if err != nil {
		t.Fatal(err)
	}
	storedManifest, err := manifest.Decode(data, "/elsewhere")
	if err != nil {
		t.Fatal(err)
	}

	address, err := storedManifest.BundleAddress(storedManifest.Installations[0])

	if err != nil {
		t.Fatal(err)
	}
	if address != formatSystemPath(t, "/srv/shop/bundles/api/bundle.json") {
		t.Errorf("expected the path of the first folder, got %s", address)
	}
}
