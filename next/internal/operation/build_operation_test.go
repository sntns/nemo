package operation_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/status"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	installerImage = "registry.example.com/shop/api:1.4.0-installer"
	webImage       = "registry.example.com/shop/web:1.4.0"

	relocatedInstallerImage = "mirror.example.com/api@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	relocatedWebImage       = "mirror.example.com/web@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	// otherBundleJSON is a bundle that another tool built.
	otherBundleJSON = `{"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0", "invocationImages": [{"imageType": "docker", "image": "` + installerImage + `"}]}`
	// dockerBundleJSON is a bundle that another tool built, and that requires a Docker.
	dockerBundleJSON = `{"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0", "invocationImages": [{"imageType": "docker", "image": "` + installerImage + `"}],
		"requiredExtensions": ["io.cnab.docker"], "custom": {"io.cnab.docker": {}}}`
	// nemoBundleJSON is a bundle that nemo built.
	nemoBundleJSON = `{"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0", "invocationImages": [{"imageType": "docker", "image": "` + installerImage + `"}],
		"images": {"web": {"image": "` + webImage + `"}, "proxy": {"image": "services.example.com/proxy:2"}},
		"definitions": {"secret": {"type": "string", "writeOnly": true}},
		"parameters": {
			"nemo-registry-auth": {"definition": "secret", "applyTo": ["install", "upgrade"], "destination": {"path": "/auth"}},
			"password": {"definition": "secret", "destination": {"env": "PASSWORD"}}}}`
)

// fakeKeychain has a login to each of these registries.
type fakeKeychain struct {
	registries []string
}

func (k fakeKeychain) Resolve(registry authn.Resource) (authn.Authenticator, error) {
	if !slices.Contains(k.registries, registry.RegistryStr()) {
		return authn.Anonymous, nil
	}
	return &authn.Basic{Username: "ci", Password: "r3gistry of " + registry.RegistryStr()}, nil
}

// lockedKeychain cannot be read.
type lockedKeychain struct{}

func (lockedKeychain) Resolve(authn.Resource) (authn.Authenticator, error) {
	return nil, errors.New("locked")
}

func newBuilder(keychain authn.Keychain) operation.Builder {
	return operation.Builder{
		Manifest: &manifest.Manifest{Name: "shop"},
		TargetID: target.Identity{Kind: "swarm", ID: "k2x9"},
		Events:   bus.New(event.Discard, "shop", "up", time.Now),
		Access: func() (target.Access, error) {
			return target.Access{Socket: "/var/run/docker.sock"}, nil
		},
		Keychain: keychain,
		NewRunID: func() string {
			return "01RUN"
		},
	}
}

func buildOperation(t *testing.T, builder operation.Builder, bundleJSON, action string) (driver.Operation, error) {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	if bundleJSON == nemoBundleJSON {
		bundle.ContractVersion = contract.Version
	}
	bundle.Images = map[string]string{
		installerImage: relocatedInstallerImage,
		webImage:       relocatedWebImage,
	}
	resolved := inputs.ResolvedInputs{
		Installation: load.Installation{
			ManifestInstallation: manifest.Installation{Name: "api"},
			Bundle:               load.RenderedBundle{Bundle: bundle},
		},
		Action:     action,
		Parameters: map[string]string{},
		SecretParameters: map[string]inputs.Secret{
			"password": inputs.NewSecret([]byte("hunter2")),
		},
	}
	return builder.BuildOperation(t.Context(), resolved, false)
}

func TestBuildOperation(t *testing.T) {
	builtOperation, err := buildOperation(t, newBuilder(fakeKeychain{}), nemoBundleJSON, "install")
	if err != nil {
		t.Fatal(err)
	}
	if revision := builtOperation.Environment["CNAB_REVISION"]; revision != "01RUN" {
		t.Errorf("expected the revision 01RUN, got %q", revision)
	}
	relocationMap := string(builtOperation.Files["/cnab/app/relocation-mapping.json"])
	expectedRelocationMap := `{"` + installerImage + `":"` + relocatedInstallerImage + `","` + webImage + `":"` + relocatedWebImage + `"}`
	if relocationMap != expectedRelocationMap {
		t.Errorf("expected the relocation map %s, got %s", expectedRelocationMap, relocationMap)
	}
}

func TestEventNodeID(t *testing.T) {
	if nodeID := operation.EventNodeID("api", "install"); nodeID != "installation:api" {
		t.Errorf("expected installation:api, got %q", nodeID)
	}
	if nodeID := operation.EventNodeID("api", status.Action); nodeID != "status:api" {
		t.Errorf("expected status:api, got %q", nodeID)
	}
}

// A status modifies nothing, whatever its bundle declares.
func TestBuildOperationModifies(t *testing.T) {
	bundleJSON := strings.TrimSuffix(otherBundleJSON, "}") + `, "actions": {"backup": {}, "restore": {"modifies": true}, "io.cnab.status": {"modifies": true}}}`
	tests := []struct {
		action   string
		expected bool
	}{
		{action: "install", expected: true},
		{action: "upgrade", expected: true},
		{action: "uninstall", expected: true},
		{action: "backup", expected: false},
		{action: "restore", expected: true},
		{action: status.Action, expected: false},
	}
	for _, tc := range tests {
		t.Run(tc.action, func(t *testing.T) {
			builtOperation, err := buildOperation(t, newBuilder(fakeKeychain{}), bundleJSON, tc.action)
			if err != nil {
				t.Fatal(err)
			}
			if builtOperation.Modifies != tc.expected {
				t.Errorf("expected %t, got %t", tc.expected, builtOperation.Modifies)
			}
		})
	}
}

// The way to the target is the whole machine: only the installers that drive the
// target are given it.
func TestBuildOperationAccess(t *testing.T) {
	tests := []struct {
		name       string
		bundleJSON string
		expected   bool
	}{
		{name: "a bundle of another tool", bundleJSON: otherBundleJSON, expected: false},
		{name: "a bundle of another tool that requires a Docker", bundleJSON: dockerBundleJSON, expected: true},
		{name: "a bundle of nemo", bundleJSON: nemoBundleJSON, expected: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builtOperation, err := buildOperation(t, newBuilder(fakeKeychain{}), tc.bundleJSON, "install")
			if err != nil {
				t.Fatal(err)
			}
			hasAccess := builtOperation.Access != nil
			if hasAccess != tc.expected {
				t.Errorf("expected an access: %t, got %v", tc.expected, builtOperation.Access)
			}
		})
	}
}

// The event bus knows the secrets of a run, the logins to the registries too, before the
// installer prints its first line.
func TestBuildOperationMasksSecrets(t *testing.T) {
	builder := newBuilder(fakeKeychain{registries: []string{"mirror.example.com"}})
	builtOperation, err := buildOperation(t, builder, nemoBundleJSON, "install")
	if err != nil {
		t.Fatal(err)
	}
	registryLogins := string(builtOperation.Files["/auth"])
	if !strings.Contains(registryLogins, "r3gistry") || builtOperation.Environment["PASSWORD"] != "hunter2" {
		t.Fatal("expected the secrets in the environment of the installer")
	}
	for _, secret := range []string{"hunter2", "r3gistry of mirror.example.com", registryLogins} {
		if strings.Contains(builder.Events.CleanText("refused: "+secret), secret) {
			t.Error("expected the bus to mask the secret")
		}
	}
}

// gill is given the logins to the registries of its images, where they are now, and
// no other.
func TestBuildOperationRegistryLogins(t *testing.T) {
	tests := []struct {
		name       string
		registries []string
		bundleJSON string
		action     string
		// expectedRegistries is nil if the installer is given no login.
		expectedRegistries []string
	}{
		{
			name:               "the registries of the images",
			registries:         []string{"mirror.example.com", "services.example.com", "registry.example.com", "other.example.com"},
			bundleJSON:         nemoBundleJSON,
			action:             "install",
			expectedRegistries: []string{"mirror.example.com", "services.example.com"},
		},
		{
			name:       "another registry",
			registries: []string{"other.example.com"},
			bundleJSON: nemoBundleJSON,
			action:     "install",
		},
		{
			name:       "an action that does not take the logins",
			registries: []string{"mirror.example.com"},
			bundleJSON: nemoBundleJSON,
			action:     "uninstall",
		},
		{
			name:       "a bundle that does not take the logins",
			registries: []string{"mirror.example.com"},
			bundleJSON: otherBundleJSON,
			action:     "install",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builtOperation, err := buildOperation(t, newBuilder(fakeKeychain{registries: tc.registries}), tc.bundleJSON, tc.action)
			if err != nil {
				t.Fatal(err)
			}

			registryLoginsJSON, isGiven := builtOperation.Files["/auth"]
			if tc.expectedRegistries == nil {
				if isGiven {
					t.Error("expected no login")
				}
				return
			}
			var registryLogins map[string]struct {
				Username string
				Password string
			}
			if err := json.Unmarshal(registryLoginsJSON, &registryLogins); err != nil {
				t.Fatal(err)
			}
			registries := slices.Sorted(maps.Keys(registryLogins))
			if !slices.Equal(registries, tc.expectedRegistries) {
				t.Errorf("expected the logins to %v, got those to %v", tc.expectedRegistries, registries)
			}
			for registry, login := range registryLogins {
				if login.Username != "ci" || login.Password != "r3gistry of "+registry {
					t.Errorf("expected the login to %s, got the login to another registry", registry)
				}
			}
		})
	}
}

// The keychain is read only for a bundle that takes the logins.
func TestBuildOperationWithLockedKeychain(t *testing.T) {
	builder := newBuilder(lockedKeychain{})
	if _, err := buildOperation(t, builder, nemoBundleJSON, "install"); err == nil {
		t.Error("expected an error for a bundle that takes the logins")
	}
	if _, err := buildOperation(t, builder, otherBundleJSON, "install"); err != nil {
		t.Errorf("expected no error for a bundle that does not take the logins, got %v", err)
	}
}
