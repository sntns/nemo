package runtime

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/opencontainers/go-digest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/target"
	"github.com/sntns/nemo/pkg/transfer"
)

func testBundle(t *testing.T) cnab.ExtendedBundle {
	t.Helper()
	writeOnly := true
	extendedBundle, err := cnab.NewBundle(bundle.Bundle{
		SchemaVersion: "1.2.0",
		Name:          "nginx",
		Version:       "1.0.0",
		InvocationImages: []bundle.InvocationImage{
			{BaseImage: bundle.BaseImage{ImageType: "docker", Image: "gill:dev"}},
		},
		RequiredExtensions: []string{cnab.DockerExtension.Key},
		Custom:             map[string]any{cnab.DockerExtension.Key: map[string]any{}},
		Definitions: definition.Definitions{
			"orchestrator": &definition.Schema{Type: "string", Enum: []any{"compose", "swarm"}},
			"port":         &definition.Schema{Type: "integer", Default: 8080},
			"region":       &definition.Schema{Type: "string"},
			"boolean":      &definition.Schema{Type: "boolean", Default: false},
			"volumes":      &definition.Schema{Type: "object"},
			"secret":       &definition.Schema{Type: "string", WriteOnly: &writeOnly},
			"settings": {
				Type:                 "object",
				Properties:           map[string]*definition.Schema{"proxy": {Properties: map[string]*definition.Schema{"port": {}}}},
				AdditionalProperties: false,
			},
		},
		Parameters: map[string]bundle.Parameter{
			cnab.ParameterOrchestrator: {Definition: "orchestrator", Required: true, Destination: &bundle.Location{EnvironmentVariable: "NEMO_ORCHESTRATOR"}},
			"port":                     {Definition: "port", Destination: &bundle.Location{EnvironmentVariable: "PORT"}},
			"region":                   {Definition: "region", Required: true, ApplyTo: []string{"install", "upgrade"}, Destination: &bundle.Location{EnvironmentVariable: "REGION"}},
			cnab.ParameterPurge:        {Definition: "boolean", ApplyTo: []string{"uninstall"}, Destination: &bundle.Location{EnvironmentVariable: "NEMO_PURGE"}},
			cnab.ParameterVolumes:      {Definition: "volumes", Destination: &bundle.Location{EnvironmentVariable: "NEMO_VOLUMES"}},
			cnab.ParameterRegistryAuth: {Definition: "secret", ApplyTo: []string{"install", "upgrade"}, Destination: &bundle.Location{EnvironmentVariable: "NEMO_REGISTRY_AUTH"}},
			"settings":                 {Definition: "settings", Destination: &bundle.Location{EnvironmentVariable: "SETTINGS"}},
		},
	})
	require.NoError(t, err)
	return extendedBundle
}

func TestParametersOf(t *testing.T) {
	t.Parallel()

	newRequest := func(action string, given map[string]string) Request {
		return Request{Bundle: testBundle(t), Stack: "demo", Action: action, Target: target.Target{Orchestrator: target.Compose}, Parameters: given}
	}

	t.Run("converted, defaulted, orchestrator from the target", func(t *testing.T) {
		t.Parallel()
		values, err := parametersOf(newRequest("install", map[string]string{"region": "eu5", "port": "9090"}), "")
		require.NoError(t, err)
		assert.Equal(t, map[string]any{cnab.ParameterOrchestrator: "compose", "port": 9090, "region": "eu5"}, values)
	})

	t.Run("only those that apply to the action", func(t *testing.T) {
		t.Parallel()
		values, err := parametersOf(newRequest("uninstall", nil), "")
		require.NoError(t, err)
		assert.Equal(t, map[string]any{cnab.ParameterOrchestrator: "compose", "port": 8080, cnab.ParameterPurge: false}, values)
	})

	t.Run("the orchestrator can't be given", func(t *testing.T) {
		t.Parallel()
		_, err := parametersOf(newRequest("install", map[string]string{"region": "eu5", cnab.ParameterOrchestrator: "swarm"}), "")
		require.EqualError(t, err, "parameter nemo-orchestrator comes from the target, it can't be given")
	})

	t.Run("volume types from the target", func(t *testing.T) {
		t.Parallel()
		request := newRequest("install", map[string]string{"region": "eu5"})
		request.Target.Volumes = map[string]target.VolumeType{"data": {VolumeDriver: target.VolumeDriver{Driver: "local"}}}
		values, err := parametersOf(request, "")
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"data": map[string]any{"driver": "local"}}, values[cnab.ParameterVolumes])

		_, err = parametersOf(newRequest("install", map[string]string{"region": "eu5", cnab.ParameterVolumes: "{}"}), "")
		require.EqualError(t, err, "parameter nemo-volumes comes from the target, it can't be given")
	})

	t.Run("registry credentials from the runtime", func(t *testing.T) {
		t.Parallel()
		values, err := parametersOf(newRequest("install", map[string]string{"region": "eu5"}), `{"ghcr.io":{"username":"bot"}}`)
		require.NoError(t, err)
		assert.Equal(t, `{"ghcr.io":{"username":"bot"}}`, values[cnab.ParameterRegistryAuth])

		_, err = parametersOf(newRequest("install", map[string]string{"region": "eu5", cnab.ParameterRegistryAuth: "{}"}), "")
		require.EqualError(t, err, "parameter nemo-registry-auth comes from docker login, it can't be given")
	})

	t.Run("checked against the definitions", func(t *testing.T) {
		t.Parallel()
		request := newRequest("install", map[string]string{"region": "eu5", "other": "x"})
		request.Target.Orchestrator = "kubernetes"
		_, err := parametersOf(request, "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "parameter other is not declared by the bundle nginx")
		assert.Contains(t, err.Error(), "parameter nemo-orchestrator:")
	})

	t.Run("a property only a nested object declares", func(t *testing.T) {
		t.Parallel()
		_, err := parametersOf(newRequest("install", map[string]string{"region": "eu5", "settings": `{"proxy": {"port": 1}, "port": 1}`}), "")
		require.ErrorContains(t, err, "parameter settings:")

		values, err := parametersOf(newRequest("install", map[string]string{"region": "eu5", "settings": `{"proxy": {"port": 1}}`}), "")
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"proxy": map[string]any{"port": float64(1)}}, values["settings"])
	})

	t.Run("required", func(t *testing.T) {
		t.Parallel()
		_, err := parametersOf(newRequest("install", nil), "")
		require.EqualError(t, err, "parameter region is required for install")
	})
}

func TestNewClaim(t *testing.T) {
	t.Parallel()

	claim, err := newClaim("demo/nginx", "install", testBundle(t), map[string]any{"region": "eu5"})
	require.NoError(t, err, "the / of <stack>/<bundle> is accepted")
	assert.Equal(t, "demo/nginx", claim.Installation)
	assert.NotEmpty(t, claim.ID)
	assert.NotEmpty(t, claim.Revision)
	assert.NotEqual(t, claim.ID, claim.Revision)

	_, err = newClaim("demo/nginx", "logs", testBundle(t), nil)
	require.Error(t, err, "an undeclared action")
}

func TestNewDriver(t *testing.T) {
	t.Parallel()

	unreachable := target.Target{Orchestrator: target.Compose, Configuration: target.Configuration{Host: "tcp://127.0.0.1:1"}}
	_, err := newDriver(context.Background(), Request{Bundle: testBundle(t), Target: unreachable}, configfile.New(""))
	require.ErrorContains(t, err, "reaching the target's Docker at tcp://127.0.0.1:1")

	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	require.NoError(t, os.WriteFile(kubeconfig, []byte(`
apiVersion: v1
kind: Config
clusters: [{name: test, cluster: {server: "https://127.0.0.1:1"}}]
contexts: [{name: test, context: {cluster: test, user: test}}]
current-context: test
users: [{name: test, user: {token: x}}]
`), 0o600))
	kubernetes := target.Installer{Driver: target.DriverKubernetes, Kubernetes: &target.Kubernetes{Namespace: "nemo", Kubeconfig: kubeconfig}}
	_, err = newDriver(context.Background(), Request{Bundle: testBundle(t), Target: unreachable, Installer: kubernetes}, configfile.New(""))
	require.NoError(t, err, "nothing is reached before the action runs")
	_, err = newDriver(context.Background(), Request{Bundle: testBundle(t), Target: target.Target{Orchestrator: target.Compose, Configuration: target.Configuration{Host: "unix:///var/run/docker.sock"}}, Installer: kubernetes}, configfile.New(""))
	require.ErrorContains(t, err, "reaches the target's Docker over tcp:// only")
	_, err = newDriver(context.Background(), Request{Bundle: testBundle(t), Target: unreachable, Installer: kubernetes, Recorded: true}, configfile.New(""))
	require.ErrorContains(t, err, "read back from the records on the target", "the cluster runs no installer whoever reaches the target chose")
}

// Only install and upgrade need the images of the services: the other
// actions load the installer alone, and the installer gets the names the
// others have once loaded.
func TestNeeded(t *testing.T) {
	t.Parallel()
	bundle := cnab.ExtendedBundle{Bundle: bundle.Bundle{InvocationImages: []bundle.InvocationImage{{BaseImage: bundle.BaseImage{Image: "gill:dev"}}}}}
	images := []transfer.Image{
		{Name: "gill:dev", Digest: digest.Digest("sha256:" + strings.Repeat("1", 64))},
		{Name: "busybox:1.37", Digest: digest.Digest("sha256:" + strings.Repeat("2", 64))},
		{Name: "unpinned:latest"},
	}
	all, named := needed(Request{Bundle: bundle, Action: cnab.ActionUpgrade}, slices.Clone(images))
	assert.Len(t, all, 3, "an upgrade runs the services")
	assert.Empty(t, named)

	alone, named := needed(Request{Bundle: bundle, Action: cnab.ActionUninstall}, slices.Clone(images))
	assert.Equal(t, []string{"gill:dev", "unpinned:latest"}, []string{alone[0].Name, alone[1].Name}, "the installer, and an image nemo can't name without its digest")
	loadedName, err := transfer.LoadedName("busybox:1.37", images[1].Digest)
	require.NoError(t, err)
	assert.Equal(t, loadedName, named["busybox:1.37"], "the name Load gives it")

	for _, action := range []string{cnab.ActionUpgrade, cnab.ActionUninstall} {
		none, named := needed(Request{Bundle: bundle, Action: action, Recorded: true}, slices.Clone(images))
		assert.Empty(t, none, "a bundle read back from the records on the target has nothing of this machine loaded: its %s finds the images loaded when it was installed", action)
		installer, err := transfer.LoadedName("gill:dev", images[0].Digest)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"gill:dev": installer, "busybox:1.37": loadedName}, map[string]string(named))
	}
}

// A bundle read back from the records on the target takes its images with
// none of the credentials docker login keeps.
func TestLoginsOf(t *testing.T) {
	directory := t.TempDir()
	encoded := base64.StdEncoding.EncodeToString([]byte("bot:s3cret"))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "config.json"), []byte(`{"auths":{"ghcr.io":{"auth":"`+encoded+`"}}}`), 0o600))
	t.Setenv("DOCKER_CONFIG", directory)
	extended := testBundle(t)
	extended.InvocationImages[0].Image = "ghcr.io/sntns/gill:dev"

	given, err := registryAuthOf(extended, nil, loginsOf(Request{}))
	require.NoError(t, err)
	assert.Contains(t, given, "ghcr.io")
	recorded, err := registryAuthOf(extended, nil, loginsOf(Request{Recorded: true}))
	require.NoError(t, err)
	assert.Empty(t, recorded)
}

// The installer's output tells none of the action's secrets: its
// credentials, those it reads from the override's packed too, and its
// secret parameters, sensitive or read from an output.
func TestSecrets(t *testing.T) {
	t.Parallel()
	sensitive := true
	extended := testBundle(t)
	extended.Definitions = definition.Definitions{"string": {Type: "string"}, "password": {Type: "string", WriteOnly: &sensitive}}
	extended.Parameters = map[string]bundle.Parameter{
		"region":       {Definition: "string", Destination: &bundle.Location{EnvironmentVariable: "REGION"}},
		"password":     {Definition: "password", Destination: &bundle.Location{EnvironmentVariable: "PASSWORD"}},
		"database-uri": {Definition: "string", Destination: &bundle.Location{EnvironmentVariable: "DATABASE_URI"}},
	}
	extended.ParameterSources = &cnab.ParameterSources{"database-uri": cnab.ParameterSource{}}
	secrets := Secrets(Request{
		Bundle:      extended,
		Parameters:  map[string]string{"region": "eu", "password": "hunter2", "database-uri": "postgres://app:pw@db/app"},
		Credentials: map[string]string{"token": "s3cret", cnab.CredentialOverride: `{"DATABASE_PASSWORD":"p4ss"}`},
	})
	assert.ElementsMatch(t, []string{"hunter2", "postgres://app:pw@db/app", "s3cret", "p4ss"}, secrets)
}
