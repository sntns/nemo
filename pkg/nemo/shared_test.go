package nemo

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/cnabio/cnab-go/valuesource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/progress"
	"github.com/sntns/nemo/pkg/runtime"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
	"github.com/sntns/nemo/pkg/target"
)

// composed gives the bundle written at path a compose project, as the
// bundles nemo builds have one.
func composed(t *testing.T, path string, project map[string]any) string {
	t.Helper()
	extended, err := cnab.LoadBundle(path)
	require.NoError(t, err)
	extended.Custom[cnab.ComposeExtension.Key] = map[string]any{
		"schemaVersion": cnab.ComposeSchemaVersion,
		"compose":       []any{map[string]any{"name": "compose.yaml", "config": project}},
	}
	data, err := json.Marshal(extended.Bundle)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

// onNetworks is a project of one service on the networks.
func onNetworks(service string, networks ...string) map[string]any {
	declared := map[string]any{}
	for _, network := range networks {
		declared[network] = map[string]any{}
	}
	return map[string]any{
		"services": map[string]any{service: map[string]any{"image": "busybox:1.37", "networks": networks}},
		"networks": declared,
	}
}

// announce emits, as an installer does, a done event for each network the
// bundle's project declares, as the stack names it.
func announce(request runtime.Request) {
	if request.Bundle.Compose == nil || request.Progress == nil || request.Action == cnab.ActionUninstall {
		return
	}
	for _, document := range request.Bundle.Compose.Documents {
		networks, _ := document.Config["networks"].(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(networks)) {
			request.Progress.Emit(progress.Event{Group: "networks", Item: request.Stack + "_" + key, State: progress.Done, Message: "created"})
		}
	}
}

// journal records what happens, in order.
type journal struct {
	mutex   sync.Mutex
	entries []string
	events  []progress.Event
}

func (journal *journal) add(entry string) {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.entries = append(journal.entries, entry)
}

func (journal *journal) Emit(event progress.Event) {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.events = append(journal.events, event)
}

func (journal *journal) index(entry string) int {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	return slices.Index(journal.entries, entry)
}

// A network two installations of five share has an installation of its
// own, with no service: the two wait for it, the three others don't, and it
// goes after the two. Up again, it does not run: its bundle is the same.
func TestUpSharesAnObjectBetweenItsUsers(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	demo := stack.Stack{Name: "demo", Target: target.Target{Orchestrator: target.Compose}}
	for name, networks := range map[string][]string{"alpha": {"mesh"}, "bravo": {"mesh"}, "charlie": {"own-c"}, "delta": {"own-d"}, "echo": {"own-e"}} {
		file := composed(t, writeBundle(t, directory, name), onNetworks(name, networks...))
		demo.Installations = append(demo.Installations, storage.InstallationSpec{Name: name, Bundle: storage.BundleReference{File: file}})
	}

	happened := &journal{}
	charlieStarted := make(chan struct{})
	nemo.execute = func(ctx context.Context, request runtime.Request) (runtime.Run, error) {
		name := request.Action + " " + request.Bundle.Name
		happened.add("start " + name)
		announce(request)
		switch name {
		case "install network.demo_mesh":
			select {
			case <-charlieStarted:
			case <-time.After(5 * time.Second):
				return runtime.Run{}, errors.New("charlie waited for the network it does not use")
			}
		case "install charlie":
			close(charlieStarted)
		}
		run, err := fake.execute(ctx, request)
		happened.add("end " + name)
		return run, err
	}

	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo, Progress: happened})
	require.NoError(t, err)
	for _, user := range []string{"alpha", "bravo"} {
		assert.Less(t, happened.index("end install network.demo_mesh"), happened.index("start install "+user), "%s waits for the network", user)
	}
	assert.Contains(t, happened.events, progress.Event{Installation: "demo", Group: "networks", Item: "demo_mesh", State: progress.Pending, Message: "shared by 2 installations"}, "the stack's row of the network")
	assert.Contains(t, happened.events, progress.Event{Installation: "demo", Group: "networks", Item: "demo_mesh", State: progress.Done, Message: "created"}, "told by its installation")
	for _, event := range happened.events {
		assert.False(t, strings.HasPrefix(event.Installation, "demo/network."), "the network has no row of an installation: %v", event)
		assert.False(t, event.Installation == "demo" && strings.HasPrefix(event.Item, "demo_own"), "a network of one installation is its own: %v", event)
	}
	network := slices.IndexFunc(fake.requests, func(request runtime.Request) bool { return request.Bundle.Name == "network.demo_mesh" })
	require.GreaterOrEqual(t, network, 0)
	assert.Empty(t, fake.requests[network].Bundle.Images, "no service, no image")
	assert.Equal(t, fake.requests[0].Bundle.InvocationImages, fake.requests[network].Bundle.InvocationImages, "the installer of the bundles")

	recorded, err := nemo.store.ListInstallations(context.Background(), "demo")
	require.NoError(t, err)
	mesh := storage.Object{Kind: storage.KindNetwork, Name: "demo_mesh"}
	for _, installation := range recorded {
		switch installation.Name {
		case "network.demo_mesh":
			assert.Equal(t, &mesh, installation.Object, "the network's installation is the network's")
		case "alpha", "bravo":
			assert.Equal(t, []storage.Object{mesh}, installation.Status.Objects, "%s records the network it shares", installation.Name)
			assert.False(t, installation.IsObject())
		}
	}
	assert.Equal(t, []storage.ObjectUse{
		{Object: mesh, Users: []string{"alpha", "bravo"}},
		{Object: storage.Object{Kind: storage.KindNetwork, Name: "demo_own-c"}, Users: []string{"charlie"}},
		{Object: storage.Object{Kind: storage.KindNetwork, Name: "demo_own-d"}, Users: []string{"delta"}},
		{Object: storage.Object{Kind: storage.KindNetwork, Name: "demo_own-e"}, Users: []string{"echo"}},
	}, storage.Objects(recorded), "an object one installation uses is listed as one two share, with its users")

	before := len(fake.requests)
	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(fake.requests[before:], func(request runtime.Request) bool { return request.Bundle.Name == "network.demo_mesh" }), "the network is there as it is")

	gone := &journal{}
	_, err = nemo.Down(context.Background(), DownRequest{Name: "demo", Progress: gone})
	require.NoError(t, err)
	for _, user := range []string{"alpha", "bravo"} {
		assert.Less(t, happened.index("end uninstall "+user), happened.index("start uninstall network.demo_mesh"), "the network goes after %s", user)
	}
	var announced []string
	for _, event := range gone.events {
		if event.State == progress.Pending {
			announced = append(announced, strings.TrimPrefix(event.Installation+" "+event.Item, "demo/"))
		}
	}
	assert.Equal(t, []string{"alpha ", "bravo ", "charlie ", "delta ", "echo ", "demo demo_mesh"}, announced, "shown in the order they go, by name within a level, the shared network last")
}

func TestUpRefusesWhatCannotBeShared(t *testing.T) {
	t.Parallel()
	for name, projects := range map[string]struct {
		alpha, bravo map[string]any
		refused      string
	}{
		"a service": {
			alpha:   map[string]any{"services": map[string]any{"web": map[string]any{"image": "busybox:1.37"}}},
			bravo:   map[string]any{"services": map[string]any{"web": map[string]any{"image": "busybox:1.37"}}},
			refused: "service demo_web is declared by alpha and bravo",
		},
		"a port": {
			alpha:   map[string]any{"services": map[string]any{"web": map[string]any{"image": "busybox:1.37", "ports": []any{"8080:80"}}}},
			bravo:   map[string]any{"services": map[string]any{"api": map[string]any{"image": "busybox:1.37", "ports": []any{"8080:8080"}}}},
			refused: "port *:8080/tcp is published by alpha and bravo",
		},
		"a volume made otherwise": {
			alpha:   map[string]any{"services": map[string]any{"web": map[string]any{"image": "busybox:1.37"}}, "volumes": map[string]any{"data": map[string]any{"driver": "local"}}},
			bravo:   map[string]any{"services": map[string]any{"api": map[string]any{"image": "busybox:1.37"}}, "volumes": map[string]any{"data": map[string]any{"driver": "nfs"}}},
			refused: "volume demo_data: alpha and bravo make it with other drivers or options",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			nemo, fake, bundleFile, _ := setup(t)
			directory := filepath.Dir(bundleFile)
			demo := stack.Stack{Name: "demo", Target: target.Target{Orchestrator: target.Compose}, Installations: []storage.InstallationSpec{
				{Name: "alpha", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "alpha"), projects.alpha)}},
				{Name: "bravo", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "bravo"), projects.bravo)}},
			}}
			_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
			require.ErrorContains(t, err, projects.refused)
			assert.Empty(t, fake.requests, "before anything is touched")
		})
	}
}

// An installation the stack drops keeps, even with purge, a volume one it
// keeps still uses.
func TestUpKeepsTheVolumeAKeptInstallationUses(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	withData := func(service string) map[string]any {
		return map[string]any{"services": map[string]any{service: map[string]any{"image": "busybox:1.37", "volumes": []any{"data:/data"}}}, "volumes": map[string]any{"data": map[string]any{}}}
	}
	demo := stack.Stack{Name: "demo", Target: target.Target{Orchestrator: target.Compose}, Installations: []storage.InstallationSpec{
		{Name: "alpha", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "alpha"), withData("web"))}},
		{Name: "bravo", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "bravo"), withData("api"))}},
	}}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)

	happened := &journal{}
	demo.Installations = demo.Installations[:1]
	_, err = nemo.Up(context.Background(), UpRequest{Stack: demo, Purge: true, Progress: happened})
	require.NoError(t, err)
	uninstalls := map[string]runtime.Request{}
	for _, request := range fake.requests {
		if request.Action == cnab.ActionUninstall {
			uninstalls[request.Bundle.Name] = request
		}
	}
	require.Contains(t, uninstalls, "bravo")
	assert.NotContains(t, uninstalls["bravo"].Parameters, cnab.ParameterPurge, "its volumes are kept")
	require.Contains(t, uninstalls, "volume.demo_data", "the volume is shared no more")
	assert.NotContains(t, uninstalls["volume.demo_data"].Parameters, cnab.ParameterPurge, "and alpha still uses it")
	assert.Contains(t, happened.events, progress.Event{Installation: "demo/bravo", Group: "volumes", Item: "demo_data", State: progress.Warning, Message: "kept: alpha still uses it"})
}

// The credentials are read once, before anything is touched, and the action
// is given them.
func TestUpReadsTheCredentialsOnce(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, _ := setup(t)
	directory := t.TempDir()
	count, script := filepath.Join(directory, "count"), filepath.Join(directory, "token.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho read >> "+count+"\nprintf s3cret\n"), 0o700))
	demo := stack.Stack{
		Name:   "demo",
		Target: target.Target{Orchestrator: target.Compose},
		Credentials: []valuesource.Strategy{
			{Name: "token", Source: valuesource.Source{Key: "command", Value: script}},
		},
		Installations: []storage.InstallationSpec{{Name: "nginx", Bundle: storage.BundleReference{File: bundleFile}}},
	}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo})
	require.NoError(t, err)
	data, err := os.ReadFile(count)
	require.NoError(t, err)
	assert.Equal(t, "read\n", string(data))
	assert.Equal(t, "s3cret", fake.last().Credentials["token"])
}

// Services that name no network join the project's default one, which two
// installations then share.
func TestUpSharesTheDefaultNetwork(t *testing.T) {
	t.Parallel()
	nemo, _, bundleFile, _ := setup(t)
	directory := filepath.Dir(bundleFile)
	alone := func(service string) map[string]any {
		return map[string]any{"services": map[string]any{service: map[string]any{"image": "busybox:1.37"}}}
	}
	demo := stack.Stack{Name: "demo", Target: target.Target{Orchestrator: target.Swarm}, Installations: []storage.InstallationSpec{
		{Name: "alpha", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "alpha"), alone("web"))}},
		{Name: "bravo", Bundle: storage.BundleReference{File: composed(t, writeBundle(t, directory, "bravo"), alone("api"))}},
	}}
	happened := &journal{}
	_, err := nemo.Up(context.Background(), UpRequest{Stack: demo, Progress: happened})
	require.NoError(t, err)
	assert.Contains(t, happened.events, progress.Event{Installation: "demo", Group: "networks", Item: "demo_default", State: progress.Pending, Message: "shared by 2 installations"})
}

// The bundle of a shared object declares it as its first user does:
// rendered as its installer will render it, the object has the same name, a
// config's or a secret's content, which a credential gives it, the same
// hash.
func TestSharedBundle(t *testing.T) {
	t.Parallel()
	_, _, bundleFile, _ := setup(t)
	path := composed(t, writeBundle(t, filepath.Dir(bundleFile), "alpha"), map[string]any{
		"services": map[string]any{"web": map[string]any{"image": "busybox:1.37", "networks": []any{"mesh"}, "volumes": []any{"data:/data"}, "configs": []any{"settings"}, "secrets": []any{"token"}}},
		"networks": map[string]any{"mesh": map[string]any{"attachable": true}},
		"volumes":  map[string]any{"data": map[string]any{}},
		"configs":  map[string]any{"settings": map[string]any{"content": "level: debug"}},
		"secrets":  map[string]any{"token": map[string]any{"environment": "TOKEN"}},
	})
	declarer, err := cnab.LoadBundle(path)
	require.NoError(t, err)
	declarer.Credentials = map[string]bundle.Credential{"token": {Location: bundle.Location{EnvironmentVariable: "TOKEN"}, ApplyTo: []string{cnab.ActionInstall}}}
	request := runtime.Request{Bundle: declarer, Stack: "demo", Action: cnab.ActionInstall, Target: target.Target{Orchestrator: target.Swarm}}
	declared, err := inventoryOf(context.Background(), request, valuesource.Set{"token": "s3cret"})
	require.NoError(t, err)
	alike := &inventory{objects: declared.objects}
	shared, err := sharing([]string{"alpha", "bravo"}, map[string]*inventory{"alpha": declared, "bravo": alike})
	require.NoError(t, err)
	require.Len(t, shared, 4, "the network, the volume, the config and the secret")

	for _, found := range shared {
		made, values, err := sharedBundle(declarer, found)
		require.NoError(t, err, found.node())
		assert.Equal(t, found.node(), made.Name)
		assert.Empty(t, made.Images, "no service, no image")
		assert.Equal(t, declarer.InvocationImages, made.InvocationImages, "the installer of its first user")
		own, err := inventoryOf(context.Background(), runtime.Request{Bundle: made, Stack: "demo", Action: cnab.ActionInstall, Target: request.Target}, values)
		require.NoError(t, err, found.node())
		assert.Equal(t, []object{found.object}, slices.Collect(maps.Keys(own.objects)), "%s declares the object alone, under its name", found.node())
		assert.Empty(t, own.services)
		key, isObject := sharedOf(made, own)
		assert.True(t, isObject)
		assert.Equal(t, found.object, key)
	}
}

// An installation nemo can't render says why without its secret values,
// which the loader may quote.
func TestInventoryOf_hidesSecrets(t *testing.T) {
	t.Parallel()
	_, _, bundleFile, _ := setup(t)
	path := composed(t, writeBundle(t, filepath.Dir(bundleFile), "alpha"), map[string]any{
		"services": map[string]any{"web": map[string]any{"image": "busybox:1.37", "ports": []any{"${PASSWORD}:80"}}},
	})
	declarer, err := cnab.LoadBundle(path)
	require.NoError(t, err)
	sensitive := true
	declarer.Definitions["password"] = &definition.Schema{Type: "string", WriteOnly: &sensitive}
	declarer.Parameters["password"] = bundle.Parameter{Definition: "password", Destination: &bundle.Location{EnvironmentVariable: "PASSWORD"}}
	_, err = inventoryOf(context.Background(), runtime.Request{Bundle: declarer, Stack: "demo", Action: cnab.ActionInstall, Target: target.Target{Orchestrator: target.Swarm}, Parameters: map[string]string{"password": "hunter2"}}, nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "hunter2")
}
