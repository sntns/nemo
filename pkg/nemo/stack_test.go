package nemo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/cnabio/cnab-go/secrets/host"
	"github.com/cnabio/cnab-go/valuesource"
	"github.com/cnabio/cnab-to-oci/relocation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/internal/testimage"
	nemobundle "github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/progress"
	"github.com/sntns/nemo/pkg/runtime"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
	"github.com/sntns/nemo/pkg/target"
	"github.com/sntns/nemo/pkg/transfer"
)

// writeBundle writes a bundle that declares region and nemo-purge, and
// depends on the bundles named.
func writeBundle(t *testing.T, directory, name string, dependsOn ...string) string {
	t.Helper()
	custom := map[string]any{cnab.DockerExtension.Key: map[string]any{}}
	if len(dependsOn) > 0 {
		requires := map[string]any{}
		for _, dependency := range dependsOn {
			requires[dependency] = map[string]any{"bundle": "registry.example.com/bundles/" + dependency + ":1.0.0", "version": map[string]any{"ranges": []any{">=1.0.0"}}}
		}
		custom[cnab.DependenciesExtension.Key] = map[string]any{"requires": requires}
	}
	data, err := json.Marshal(bundle.Bundle{
		SchemaVersion:      "1.2.0",
		Name:               name,
		Version:            "1.0.0",
		InvocationImages:   []bundle.InvocationImage{{BaseImage: bundle.BaseImage{ImageType: "docker", Image: "gill:dev"}}},
		RequiredExtensions: []string{cnab.DockerExtension.Key},
		Custom:             custom,
		Definitions:        definition.Definitions{"string": &definition.Schema{Type: "string"}, "boolean": &definition.Schema{Type: "boolean"}},
		Parameters: map[string]bundle.Parameter{
			"region":            {Definition: "string", Destination: &bundle.Location{EnvironmentVariable: "REGION"}},
			cnab.ParameterPurge: {Definition: "boolean", ApplyTo: []string{"uninstall"}, Destination: &bundle.Location{EnvironmentVariable: "NEMO_PURGE"}},
		},
	})
	require.NoError(t, err)
	path := filepath.Join(directory, name+".json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestUpAndDown(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)
	database, web := writeBundle(t, directory, "database"), writeBundle(t, directory, "web", "database")

	actions := func(from int) []string {
		var result []string
		for _, request := range fake.requests[from:] {
			result = append(result, request.Action+" "+request.Bundle.Name)
		}
		return result
	}
	demo := stack.Stack{
		Name:       "demo",
		Target:     target.Target{Orchestrator: target.Compose},
		Parameters: map[string]string{"region": "eu5", "unknown": "x"},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: web}},
			{Name: "database", Bundle: storage.BundleReference{File: database}, Parameters: map[string]string{"region": "eu6"}},
		},
	}

	result, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, []string{"install database", "install web"}, actions(0), "dependencies first")
	assert.Len(t, result.Runs, 2)
	assert.Equal(t, map[string]string{"region": "eu6"}, fake.requests[0].Parameters, "the bundle's own parameters win")
	assert.Equal(t, map[string]string{"region": "eu5"}, fake.requests[1].Parameters, "the stack's, those the bundle declares")

	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, []string{"upgrade database", "upgrade web"}, actions(2))

	demo.Installations = demo.Installations[1:]
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, []string{"upgrade database", "uninstall web"}, actions(4), "a bundle the stack no longer has is uninstalled")

	result, err = nemo.Down(ctx, DownRequest{Name: "demo", Purge: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"uninstall database"}, actions(6))
	assert.Equal(t, "true", fake.last().Parameters[cnab.ParameterPurge])
	assert.Len(t, result.Runs, 1)

	result, err = nemo.Down(ctx, DownRequest{Name: "demo"})
	require.NoError(t, err, "a stack already down")
	assert.Empty(t, result.Runs)
}

func TestUpDropsTheParametersTheStackNoLongerGives(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	demo := stack.Stack{
		Name:          "demo",
		Target:        target.Target{Orchestrator: target.Compose},
		Parameters:    map[string]string{"region": "eu5"},
		Installations: []storage.InstallationSpec{{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, filepath.Dir(bundleFile), "web")}}},
	}
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	demo.Parameters = nil
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "upgrade", fake.last().Action)
	assert.NotContains(t, fake.last().Parameters, "region", "back to the bundle's default, not the recorded eu5")
}

func TestDownDependantsFirst(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Swarm},
		Installations: []storage.InstallationSpec{
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}},
		},
	}
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	_, err = nemo.Down(ctx, DownRequest{Name: "demo"})
	require.NoError(t, err)
	assert.Equal(t, "web", fake.requests[2].Bundle.Name)
	assert.Equal(t, "database", fake.requests[3].Bundle.Name)
}

// fakeRegistry holds bundles by their reference, and lists their tags.
type fakeRegistry map[string]string

func (registry fakeRegistry) ListTags(ctx context.Context, repository cnab.OCIReference) ([]string, error) {
	var tags []string
	for reference := range registry {
		if repositoryOf, tag, _ := strings.Cut(reference, ":"); repositoryOf == repository.Named.Name() {
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

func TestUpResolvesAMissingDependency(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	registry := fakeRegistry{
		"registry.example.com/bundles/database:1.0.0":     writeBundle(t, directory, "database"),
		"registry.example.com/bundles/database:1.2.0":     writeBundle(t, directory, "database"),
		"registry.example.com/bundles/database:2.0.0-rc1": writeBundle(t, directory, "database"),
	}
	nemo.tags = registry
	nemo.load = func(ctx context.Context, source string) (cnab.BundleReference, error) {
		if reference, ok := strings.CutPrefix(source, "docker://"); ok {
			file, found := registry[reference]
			if !found {
				return cnab.BundleReference{}, fmt.Errorf("%s not found", reference)
			}
			return LoadBundle(ctx, file)
		}
		return LoadBundle(ctx, source)
	}
	demo := stack.Stack{
		Name:          "demo",
		Target:        target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}}},
	}

	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "database", fake.requests[0].Bundle.Name, "the dependency, from its registry, first")
	assert.Equal(t, "web", fake.requests[1].Bundle.Name)

	nemo.tags = fakeRegistry{}
	_, err = nemo.Up(context.Background(), UpRequest{Stack: stack.Stack{Name: "other", Target: demo.Target, Installations: demo.Installations}})
	require.ErrorContains(t, err, "stack other: dependency registry.example.com/bundles/database:1.0.0")
}

func TestUpFromARemote(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)

	// A bundle pushed to an OCI layout, as nemo bundle build -o oci:… does.
	installer := filepath.Join(directory, "gill.oci")
	testimage.Write(t, installer)
	installerLocation := nemobundle.Location{Transport: nemobundle.Layout, Path: installer}
	descriptor, err := installerLocation.Resolve(ctx)
	require.NoError(t, err)
	extended, err := cnab.LoadBundle(writeBundle(t, directory, "database"))
	require.NoError(t, err)
	extended.InvocationImages[0].BaseImage = bundle.BaseImage{ImageType: "docker", Image: "gill:latest", Digest: descriptor.Digest.String(), Size: uint64(descriptor.Size), MediaType: descriptor.MediaType}
	destination := nemobundle.Location{Transport: nemobundle.Layout, Path: filepath.Join(directory, "artifacts", "database.oci")}
	_, err = nemobundle.Push(ctx, extended, []transfer.Image{installerLocation.Image("gill:latest")}, destination)
	require.NoError(t, err)

	_, err = nemo.Up(ctx, UpRequest{Stack: stack.Stack{
		Name:          "demo",
		Target:        target.Target{Orchestrator: target.Compose},
		Remote:        "oci:" + filepath.Join(directory, "artifacts", "{{ .Component }}.oci"),
		Installations: []storage.InstallationSpec{{Name: "database", Bundle: storage.BundleReference{Version: "1.0.0"}}},
	}})
	require.NoError(t, err)
	assert.Equal(t, "database", fake.last().Bundle.Name, "pulled from the layout")
	assert.Nil(t, fake.last().Relocation, "a layout's images are on no registry")

	_, err = nemo.Up(ctx, UpRequest{Stack: stack.Stack{
		Name:          "demo",
		Target:        target.Target{Orchestrator: target.Compose},
		Remote:        "oci:" + filepath.Join(directory, "artifacts", "{{ .Component }}.oci"),
		Installations: []storage.InstallationSpec{{Name: "web", Bundle: storage.BundleReference{Version: "1.0.0"}}},
	}})
	require.ErrorContains(t, err, "web", "no bundle at the remote's location of web")
}

func TestRelocationIsKept(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	ctx := context.Background()
	extended, err := cnab.LoadBundle(bundleFile)
	require.NoError(t, err)
	relocated := relocation.ImageRelocationMap{"gill:dev": "ghcr.io/sntns/nginx@sha256:" + strings.Repeat("a", 64)}

	_, err = nemo.act(ctx, cnab.ActionInstall, ActionRequest{
		InstallationSpec: storage.InstallationSpec{Stack: "demo", Credentials: []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "path", Value: token}}}},
		Target:           target.Target{Orchestrator: target.Compose},
	}, &cnab.BundleReference{Definition: extended, RelocationMap: relocated})
	require.NoError(t, err)
	assert.Equal(t, relocated, fake.last().Relocation, "the runtime gets it")

	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: demoNginx})
	require.NoError(t, err)
	assert.Equal(t, relocated, fake.last().Relocation, "the installation kept it")
}

func TestUp_stackCredentials(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Credentials: []valuesource.Strategy{
			{Name: "token", Source: valuesource.Source{Key: "path", Value: token}},
			{Name: "unused", Source: valuesource.Source{Key: "value", Value: "x"}},
		},
		Installations: []storage.InstallationSpec{
			{Name: "nginx", Bundle: storage.BundleReference{File: bundleFile}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, filepath.Dir(bundleFile), "database")}},
		},
	}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	require.Len(t, fake.requests, 2)
	given := map[string]valuesource.Set{}
	for _, request := range fake.requests {
		given[request.Bundle.Name] = request.Credentials
	}
	assert.Equal(t, valuesource.Set{"token": "s3cret"}, given["nginx"], "the stack's credentials its bundle declares")
	assert.Empty(t, given["database"], "none for a bundle that declares none")
}

func TestUpResolvesADependencyFromTheRemote(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)
	built := map[string]string{"oci:/build/database.oci": writeBundle(t, directory, "database")}
	version := "1.0.0"
	nemo.tags = fakeRegistry{}
	nemo.load = func(ctx context.Context, source string) (cnab.BundleReference, error) {
		file, found := built[source]
		if !found && strings.Contains(source, ":") {
			return cnab.BundleReference{}, fmt.Errorf("%s not found", source)
		}
		loaded, err := LoadBundle(ctx, cmp.Or(file, source))
		if found {
			loaded.Definition.Version = version
		}
		return loaded, err
	}
	demo := stack.Stack{
		Name:          "demo",
		Target:        target.Target{Orchestrator: target.Compose},
		Remote:        "oci:/build/{{ .Component }}.oci",
		Installations: []storage.InstallationSpec{{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}}},
	}

	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "database", fake.requests[0].Bundle.Name, "the dependency first")
	database, err := nemo.store.GetInstallation(ctx, "demo", "database")
	require.NoError(t, err)
	assert.Equal(t, "oci:/build/database.oci", database.Status.BundleReference, "from the stack's remote, with no registry")

	version = "0.1.0"
	_, err = nemo.Up(ctx, UpRequest{Stack: stack.Stack{Name: "other", Target: demo.Target, Remote: demo.Remote, Installations: demo.Installations}})
	require.ErrorContains(t, err, "the stack's remote has it at oci:/build/database.oci: version 0.1.0 is in none of >=1.0.0", "not the registry's instead")
}

func TestUpAnnouncesInstallations(t *testing.T) {
	t.Parallel()
	nemo, _, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	var announced []string
	events := progress.SinkFunc(func(event progress.Event) {
		if event.Group == progress.Installation {
			announced = append(announced, fmt.Sprintf("%s %s %s", event.Installation, event.State, event.Message))
		}
	})
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
		},
	}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo, Progress: events})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"demo/database pending install", "demo/web pending install",
		"demo/database working install", "demo/database done install",
		"demo/web working install", "demo/web done install",
	}, announced, "every installation waits first, in the order of the dependencies")
}

func TestUpOnly(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
			{Name: "cache", Bundle: storage.BundleReference{File: writeBundle(t, directory, "cache")}},
		},
	}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	require.Len(t, fake.requests, 3)

	demo.Installations = demo.Installations[:2]
	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo, Only: []string{"web"}})
	require.NoError(t, err)
	require.Len(t, fake.requests, 4, "web alone: its database is left as it is, and the cache the manifest no longer has is not uninstalled")
	assert.Equal(t, "upgrade web", fake.last().Action+" "+fake.last().Bundle.Name)

	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo, Only: []string{"cache"}})
	require.EqualError(t, err, "stack demo has no installation cache")

	_, err = nemo.Down(context.Background(), DownRequest{Name: "demo"})
	require.NoError(t, err)
	before := len(fake.requests)
	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo, Only: []string{"web"}})
	require.NoError(t, err)
	var actions []string
	for _, request := range fake.requests[before:] {
		actions = append(actions, request.Action+" "+request.Bundle.Name)
	}
	assert.Equal(t, []string{"install database", "install web"}, actions, "web alone, with its database not installed")
}

func TestDown_failedInstall(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
		},
	}
	run := func(action func() error) []string {
		before := len(fake.requests)
		_ = action()
		var done []string
		for _, request := range fake.requests[before:] {
			done = append(done, request.Action+" "+request.Bundle.Name)
		}
		return done
	}
	up := func() error { _, err := nemo.Up(context.Background(), UpRequest{Stack: demo}); return err }
	down := func() error { _, err := nemo.Down(context.Background(), DownRequest{Name: "demo"}); return err }

	fake.failing = map[string]bool{"web": true}
	assert.Equal(t, []string{"install database", "install web"}, run(up))
	fake.failing = nil
	assert.Equal(t, []string{"uninstall web", "uninstall database"}, run(down), "an install that failed may have left services: down removes them too")

	fake.failing = map[string]bool{"web": true}
	assert.Equal(t, []string{"install database", "install web"}, run(up))
	fake.failing = nil
	assert.Equal(t, []string{"upgrade database", "install web"}, run(up), "and up installs it again, rather than upgrading it")
}

// checkable declares the validate action in the bundle written at path, as the bundles nemo builds do.
func checkable(t *testing.T, path string) string {
	t.Helper()
	extended, err := cnab.LoadBundle(path)
	require.NoError(t, err)
	extended.Actions = map[string]bundle.Action{cnab.ActionValidate: {Stateless: true}}
	data, err := json.Marshal(extended.Bundle)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestUpChecksEveryBundleFirst(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: checkable(t, writeBundle(t, directory, "web", "database"))}},
			{Name: "database", Bundle: storage.BundleReference{File: checkable(t, writeBundle(t, directory, "database"))}},
			{Name: "cache", Bundle: storage.BundleReference{File: writeBundle(t, directory, "cache")}},
		},
	}
	actions := func(from int) []string {
		var result []string
		for _, request := range fake.requests[from:] {
			result = append(result, request.Action+" "+request.Bundle.Name)
		}
		return result
	}

	fake.failing = map[string]bool{"web": true}
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.Error(t, err)
	assert.ElementsMatch(t, []string{"validate database", "validate web"}, actions(0), "a check that fails stops up before it installs anything")
	installations, _ := nemo.Installations(ctx, "demo")
	assert.Empty(t, installations, "a check records nothing")

	fake.failing = nil
	result, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"validate database", "validate web"}, actions(2)[:2])
	assert.ElementsMatch(t, []string{"install cache", "install database", "install web"}, actions(4), "a bundle that can't be checked is installed in its turn")
	assert.Len(t, result.Runs, 3)
}

// A down gives each uninstall the credentials of the manifest, which the
// records keep without their value: the installation's own over the
// stack's.
func TestManifestCredentials(t *testing.T) {
	t.Parallel()
	stacks := func(name string) valuesource.Strategy {
		return valuesource.Strategy{Name: name, Source: valuesource.Source{Key: "value", Value: "the stack's"}}
	}
	own := valuesource.Strategy{Name: "token", Source: valuesource.Source{Key: "value", Value: "nginx's"}}
	nemo := &Nemo{opened: map[string]*session{"demo": {manifest: &stack.Stack{
		Credentials:   []valuesource.Strategy{stacks("token"), stacks("password"), stacks("undeclared")},
		Installations: []storage.InstallationSpec{{Name: "nginx", Credentials: []valuesource.Strategy{own}}},
	}}}}
	nginx := cnab.ExtendedBundle{Bundle: bundle.Bundle{Name: "nginx", Credentials: map[string]bundle.Credential{"token": {}, "password": {}}}}
	assert.Equal(t, []valuesource.Strategy{stacks("password"), own}, nemo.manifestCredentials("demo", nginx))
	assert.Nil(t, nemo.manifestCredentials("other", nginx), "a stack nemo has no manifest of")
}

// overridable declares nemo-override and nemo-credentials in the bundle written at path, as the bundles nemo builds do.
func overridable(t *testing.T, path string) string {
	t.Helper()
	extended, err := cnab.LoadBundle(path)
	require.NoError(t, err)
	extended.Parameters[cnab.ParameterOverride] = bundle.Parameter{Definition: "string", Destination: &bundle.Location{EnvironmentVariable: "NEMO_OVERRIDE"}}
	extended.Credentials = map[string]bundle.Credential{cnab.CredentialOverride: {Location: bundle.Location{EnvironmentVariable: "NEMO_CREDENTIALS"}, ApplyTo: []string{cnab.ActionInstall, cnab.ActionUpgrade}}}
	data, err := json.Marshal(extended.Bundle)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestUpGivesTheOverride(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	directory := filepath.Dir(bundleFile)
	override := "secrets:\n  acme-secret: { environment: ACME_SECRET }\n"
	demo := stack.Stack{
		Name:        "demo",
		Target:      target.Target{Orchestrator: target.Compose},
		Credentials: []valuesource.Strategy{{Name: "acme-secret", Source: valuesource.Source{Key: "value", Value: "s3cret"}}},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: overridable(t, writeBundle(t, directory, "web"))}, Override: override},
			{Name: "database", Bundle: storage.BundleReference{File: overridable(t, writeBundle(t, directory, "database"))}},
		},
	}
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	requests := map[string]runtime.Request{}
	for _, request := range fake.requests {
		requests[request.Bundle.Name] = request
	}
	assert.Equal(t, override, requests["web"].Parameters[cnab.ParameterOverride], "the installer gets the override")
	assert.JSONEq(t, `{"ACME_SECRET":"s3cret"}`, requests["web"].Credentials[cnab.CredentialOverride], "and the stack's credential it reads")
	assert.NotContains(t, requests["database"].Credentials, cnab.CredentialOverride, "a bundle without an override gets none of them")
	web, err := nemo.Installation(ctx, "demo", "web")
	require.NoError(t, err)
	assert.Equal(t, override, web.Parameters[cnab.ParameterOverride], "recorded with the parameters")

	demo.Installations = append(demo.Installations, storage.InstallationSpec{Name: "cache", Bundle: storage.BundleReference{File: writeBundle(t, directory, "cache")}, Override: override})
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.ErrorContains(t, err, "the bundle cache was built by a nemo that can't take an override")

	demo.Installations[2].Override = "- not a document"
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.ErrorContains(t, err, "cache: override: a compose document", "checked when the stack is read")
}

// Up runs side by side the bundles that do not depend on each other, and a
// bundle once those it depends on are done; after a failure, it starts no
// other but lets those under way end.
func TestUpInParallel(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database", "cache")}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
			{Name: "cache", Bundle: storage.BundleReference{File: writeBundle(t, directory, "cache")}},
		},
	}
	// database and cache each wait for the other to start: run one after the other, they would never end.
	var both sync.WaitGroup
	both.Add(2)
	nemo.execute = func(ctx context.Context, request runtime.Request) (runtime.Run, error) {
		if request.Bundle.Name != "web" {
			both.Done()
			both.Wait()
		}
		return fake.execute(ctx, request)
	}
	finished := make(chan error)
	go func() { _, err := nemo.Up(context.Background(), UpRequest{Stack: demo}); finished <- err }()
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("database and cache did not run side by side")
	}
	require.Len(t, fake.requests, 3)
	assert.Equal(t, "web", fake.last().Bundle.Name, "web waits for both")

	nemo.execute = fake.execute
	fake.failing = map[string]bool{"database": true}
	before := len(fake.requests)
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.Error(t, err)
	var actions []string
	for _, request := range fake.requests[before:] {
		actions = append(actions, request.Action+" "+request.Bundle.Name)
	}
	assert.ElementsMatch(t, []string{"upgrade database", "upgrade cache"}, actions, "the cache ends, web does not start")
}

// writeOutputBundles writes a database that gives its URI, its own unless it is given one, and a web
// application that reads it from the database's output.
func writeOutputBundles(t *testing.T, directory string, sensitive bool) (database, web string) {
	t.Helper()
	write := func(name string, edit func(cnabBundle *bundle.Bundle)) string {
		cnabBundle := bundle.Bundle{
			SchemaVersion:      "1.2.0",
			Name:               name,
			Version:            "1.0.0",
			InvocationImages:   []bundle.InvocationImage{{BaseImage: bundle.BaseImage{ImageType: "docker", Image: "gill:dev"}}},
			RequiredExtensions: []string{cnab.DockerExtension.Key},
			Custom:             map[string]any{cnab.DockerExtension.Key: map[string]any{}},
			Definitions:        definition.Definitions{"string": &definition.Schema{Type: "string"}},
			Parameters: map[string]bundle.Parameter{
				"database-uri": {Definition: "string", Destination: &bundle.Location{EnvironmentVariable: "DATABASE_URI"}},
			},
		}
		edit(&cnabBundle)
		data, err := json.Marshal(cnabBundle)
		require.NoError(t, err)
		path := filepath.Join(directory, name+".json")
		require.NoError(t, os.WriteFile(path, data, 0o600))
		return path
	}
	database = write("database", func(cnabBundle *bundle.Bundle) {
		cnabBundle.Definitions["nemo-output-uri"] = &definition.Schema{Type: "string", WriteOnly: &sensitive}
		cnabBundle.Outputs = map[string]bundle.Output{"uri": {Definition: "nemo-output-uri", ApplyTo: []string{cnab.ActionInstall, cnab.ActionUpgrade}, Path: "/cnab/app/outputs/uri"}}
		cnabBundle.Custom[cnab.OutputsExtension.Key] = map[string]any{"uri": map[string]any{"value": "${DATABASE_URI:-postgres://database:5432/app}"}}
	})
	web = write("web", func(cnabBundle *bundle.Bundle) {
		cnabBundle.RequiredExtensions = append(cnabBundle.RequiredExtensions, cnab.ParameterSourcesExtension.Key)
		cnabBundle.Custom[cnab.DependenciesExtension.Key] = map[string]any{"requires": map[string]any{"database": map[string]any{"bundle": "registry.example.com/bundles/database:1.0.0"}}}
		cnabBundle.Custom[cnab.ParameterSourcesExtension.Key] = map[string]any{
			"database-uri": map[string]any{"priority": []any{"dependencies.output"}, "sources": map[string]any{"dependencies.output": map[string]any{"dependency": "database", "name": "uri"}}},
		}
	})
	return database, web
}

// A parameter read from an output may hold a secret whatever the bundle
// says of it: a dependency's sensitive output, an external installation's,
// which nothing describes. nemo neither records nor returns its value.
func TestASourcedValueIsNotRecorded(t *testing.T) {
	t.Parallel()
	nemo, _, bundleFile, _ := setup(t)
	ctx := context.Background()
	database, web := writeOutputBundles(t, filepath.Dir(bundleFile), true)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: web}},
			{Name: "database", Bundle: storage.BundleReference{File: database}, Parameters: map[string]string{"database-uri": "postgres://app:s3cret@database:5432/app"}},
		},
	}
	unrecorded := func(secret string) {
		t.Helper()
		result, err := nemo.Up(ctx, UpRequest{Stack: demo})
		require.NoError(t, err)
		index := slices.IndexFunc(result.Runs, func(run Run) bool { return run.Bundle.Name == "web" })
		require.GreaterOrEqual(t, index, 0)
		assert.Equal(t, Redacted, result.Runs[index].Parameters["database-uri"], "not returned")
		err = filepath.Walk(filepath.Join(filepath.Dir(bundleFile), "home", "demo", "installations", "web"), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.NotContains(t, string(data), secret, "%s holds it", path)
			return nil
		})
		require.NoError(t, err)
	}

	unrecorded("s3cret")
	demo.Installations[1] = storage.InstallationSpec{Name: "database", External: &storage.External{Outputs: map[string]valuesource.Source{
		"uri": {Key: host.SourceValue, Value: "postgres://app:hunter2@managed:5432/app"},
	}}}
	unrecorded("hunter2")
}

// A parameter the bundle reads from an output of a dependency is the output's value with the
// dependency's parameters, worked out before the dependency runs: a sensitive output, never
// recorded, included, and with the dependency left alone.
func TestUpGivesTheOutputOfADependency(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	database, web := writeOutputBundles(t, filepath.Dir(bundleFile), true)
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: web}},
			{Name: "database", Bundle: storage.BundleReference{File: database}},
		},
	}
	requests := func() map[string]runtime.Request {
		byName := map[string]runtime.Request{}
		for _, request := range fake.requests {
			byName[request.Bundle.Name] = request
		}
		return byName
	}

	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "postgres://database:5432/app", requests()["web"].Parameters["database-uri"], "the database's own")

	demo.Installations[1].Parameters = map[string]string{"database-uri": "postgres://managed:5432/app"}
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "postgres://managed:5432/app", requests()["web"].Parameters["database-uri"], "the one the database is given")

	fake.requests = nil
	_, err = nemo.Up(ctx, UpRequest{Stack: demo, Only: []string{"web"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"web"}, slices.Collect(maps.Keys(requests())), "the database left alone")
	assert.Equal(t, "postgres://managed:5432/app", requests()["web"].Parameters["database-uri"])

	demo.Installations[0].Parameters = map[string]string{"database-uri": "postgres://elsewhere:5432/app"}
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, "postgres://elsewhere:5432/app", requests()["web"].Parameters["database-uri"], "a parameter given wins over its source")
}

// An installation acted on alone reads the output of its dependency's last run, as nemo recorded it:
// a sensitive output is not, and nemo up works it out instead.
func TestInstallReadsTheRecordedOutputOfADependency(t *testing.T) {
	t.Parallel()
	for _, sensitive := range []bool{false, true} {
		t.Run(fmt.Sprint("sensitive ", sensitive), func(t *testing.T) {
			t.Parallel()
			nemo, fake, bundleFile, _ := setup(t)
			ctx := context.Background()
			database, web := writeOutputBundles(t, filepath.Dir(bundleFile), sensitive)
			compose := target.Target{Orchestrator: target.Compose}

			fake.outputs = map[string]string{"uri": "postgres://database:5432/app"}
			_, err := nemo.Install(ctx, ActionRequest{InstallationSpec: storage.InstallationSpec{Stack: "demo"}, BundleSource: database, Target: compose})
			require.NoError(t, err)
			fake.outputs = nil
			_, err = nemo.Install(ctx, ActionRequest{InstallationSpec: storage.InstallationSpec{Stack: "demo"}, BundleSource: web, Target: compose})
			require.NoError(t, err)
			if sensitive {
				assert.NotContains(t, fake.last().Parameters, "database-uri", "never recorded")
			} else {
				assert.Equal(t, "postgres://database:5432/app", fake.last().Parameters["database-uri"])
			}
		})
	}
}

// An external installation is provided outside the stack: nemo deploys nothing for it, and gives its
// dependants the outputs the stack gives it. One that nemo installed before is uninstalled.
func TestUpWithAnExternalInstallation(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	ctx := context.Background()
	database, web := writeOutputBundles(t, filepath.Dir(bundleFile), true)
	actions := func(from int) []string {
		var result []string
		for _, request := range fake.requests[from:] {
			result = append(result, request.Action+" "+request.Bundle.Name)
		}
		return result
	}
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: web}},
			{Name: "database", Bundle: storage.BundleReference{File: database}},
		},
	}
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, []string{"install database", "install web"}, actions(0))

	demo.Installations[1] = storage.InstallationSpec{Name: "database", External: &storage.External{Outputs: map[string]valuesource.Source{
		"uri": {Key: "value", Value: "postgres://managed:5432/app"},
	}}}
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Equal(t, []string{"upgrade web", "uninstall database"}, actions(2), "nothing deployed for it, the one installed before uninstalled")
	assert.Equal(t, "postgres://managed:5432/app", fake.requests[2].Parameters["database-uri"], "the output the stack gives it")

	_, err = nemo.Up(ctx, UpRequest{Stack: demo, Only: []string{"database"}})
	require.ErrorContains(t, err, "installation database of the stack demo is external: nemo deploys nothing for it")

	demo.Installations[1].External.Outputs = nil
	_, err = nemo.Up(ctx, UpRequest{Stack: demo})
	require.ErrorContains(t, err, "the external installation database gives no output uri")
}

func TestUpAndDownTellTheirPlanning(t *testing.T) {
	t.Parallel()
	nemo, _, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	var happened []string
	events := progress.SinkFunc(func(event progress.Event) {
		switch {
		case event.Group == progress.Plan:
			happened = append(happened, fmt.Sprintf("%s %s %s %d/%d", event.Installation, event.State, event.Message, event.Current, event.Total))
		case event.Group == progress.Installation && event.State == progress.Working:
			happened = append(happened, event.Message+" "+event.Installation)
		}
	})
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database")}},
			{Name: "database", Bundle: storage.BundleReference{File: writeBundle(t, directory, "database")}},
		},
	}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo, Progress: events})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"demo working opening the records 0/0",
		"demo working loading bundles 0/2", "demo working loading bundles 1/2", "demo working loading bundles 2/2",
		"demo working reading the records 0/0",
		"demo working rendering installations 1/2", "demo working rendering installations 2/2",
		"demo done  0/0",
		"install demo/database", "install demo/web",
	}, happened, "each step before the actions")

	happened = nil
	demo.Installations = demo.Installations[1:]
	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo, Progress: events})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"demo working opening the records 0/0",
		"demo working loading bundles 0/1", "demo working loading bundles 1/1",
		"demo working reading the records 0/0",
		"demo working rendering installations 1/1",
		"demo done  0/0",
		"upgrade demo/database",
		"demo working loading bundles 1/1",
		"demo working rendering installations 1/1",
		"demo done  0/0",
		"uninstall demo/web",
	}, happened, "and again before the installations the manifest no longer has")

	happened = nil
	_, err = nemo.Down(context.Background(), DownRequest{Name: "demo", Progress: events})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"demo working opening the records 0/0",
		"demo working reading the records 0/0",
		"demo working loading bundles 1/1",
		"demo working rendering installations 1/1",
		"demo done  0/0",
		"uninstall demo/database",
	}, happened, "down too")
}

// The bundles a stack lists load at once, then the dependencies it lacks,
// those of a round at once too.
func TestUpLoadsTheBundlesAtOnce(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	registry := fakeRegistry{
		"registry.example.com/bundles/database:1.0.0": writeBundle(t, directory, "database"),
		"registry.example.com/bundles/cache:1.0.0":    writeBundle(t, directory, "cache"),
	}
	nemo.tags = registry
	var mutex sync.Mutex
	arrived, release := 0, make(chan struct{})
	together := func() error {
		mutex.Lock()
		arrived++
		current := release
		if arrived%2 == 0 {
			close(release)
			release = make(chan struct{})
		}
		mutex.Unlock()
		select {
		case <-current:
			return nil
		case <-time.After(5 * time.Second):
			return errors.New("loaded alone")
		}
	}
	nemo.load = func(ctx context.Context, source string) (cnab.BundleReference, error) {
		if err := together(); err != nil {
			return cnab.BundleReference{}, err
		}
		if reference, ok := strings.CutPrefix(source, "docker://"); ok {
			return LoadBundle(ctx, registry[reference])
		}
		return LoadBundle(ctx, source)
	}
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Installations: []storage.InstallationSpec{
			{Name: "web", Bundle: storage.BundleReference{File: writeBundle(t, directory, "web", "database", "cache")}},
			{Name: "api", Bundle: storage.BundleReference{File: writeBundle(t, directory, "api", "database")}},
		},
	}

	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.Len(t, fake.requests, 4)
}

func TestAtOnceKeepsTheOrder(t *testing.T) {
	t.Parallel()
	slowFirst := func(i int) { time.Sleep(time.Duration(3-i) * 20 * time.Millisecond) }
	results, err := atOnce(context.Background(), 3, func(_ context.Context, i int) (int, error) {
		slowFirst(i)
		return i * 10, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []int{0, 10, 20}, results, "in their order, not as they end")

	_, err = atOnce(context.Background(), 3, func(_ context.Context, i int) (int, error) {
		slowFirst(i)
		return 0, fmt.Errorf("load %d", i)
	})
	assert.EqualError(t, err, "load 0", "the first in their order, not the first to fail")
}
