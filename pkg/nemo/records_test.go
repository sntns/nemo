package nemo

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/valuesource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/progress"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
	"github.com/sntns/nemo/pkg/storage/file"
	"github.com/sntns/nemo/pkg/target"
)

// recordsOnTarget stands for the records of a stack on its target: a store
// of their own, which the test reads and writes as whoever reaches the
// target could.
type recordsOnTarget struct {
	storage.Store
	owner string
}

func (records *recordsOnTarget) Owner() string { return records.owner }

func (records *recordsOnTarget) SetOwner(_ context.Context, owner string) error {
	records.owner = owner
	return nil
}

func (records *recordsOnTarget) Close(context.Context) error { return nil }

// onTarget gives the stacks that keep their records on their target the
// same store, and returns it.
func onTarget(t *testing.T, nemo *Nemo) *recordsOnTarget {
	t.Helper()
	records := &recordsOnTarget{Store: file.New(t.TempDir())}
	nemo.openTarget = func(context.Context, stack.Stack, bool) (targetRecords, error) { return records, nil }
	return records
}

// demoOnTarget is the stack demo, its records on its target, the nginx
// bundle in it, and the token read from its file.
func demoOnTarget(bundleFile, token string) stack.Stack {
	return stack.Stack{
		Name:    "demo",
		Records: stack.RecordsTarget,
		Target: target.Target{Orchestrator: target.Compose, Configuration: target.Configuration{
			Host: "tcp://docker.example:2376", TLS: &target.TLS{CA: &valuesource.Source{Key: "path", Value: token}},
		}},
		Credentials:   []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "path", Value: token}}},
		Installations: []storage.InstallationSpec{{Name: "nginx", Bundle: storage.BundleReference{File: bundleFile}}},
	}
}

// Whoever reaches a target can write the records on it: they keep no
// credential or TLS source, which nemo would read again on the machine it
// runs on, and the paths of that machine with them.
func TestRecordsOnTheTarget_keepNoSource(t *testing.T) {
	t.Parallel()
	nemo, _, bundleFile, token := setup(t)
	nemo.manifests = stack.NewStore(filepath.Join(filepath.Dir(bundleFile), "home"))
	records := onTarget(t, nemo)
	ctx := context.Background()
	demo := demoOnTarget(bundleFile, token)
	require.NoError(t, nemo.manifests.Save(demo, ""))

	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	installation, err := records.GetInstallation(ctx, "demo", "nginx")
	require.NoError(t, err)
	assert.Empty(t, installation.Credentials)
	assert.Nil(t, installation.Target.TLS)
	assert.Equal(t, "tcp://docker.example:2376", installation.Target.Host, "where it is, as data")
	claim, err := records.GetRun(ctx, "demo", "nginx", installation.Status.RunID)
	require.NoError(t, err)
	custom, err := json.Marshal(claim.Custom)
	require.NoError(t, err)
	assert.NotContains(t, string(custom), token)
	assert.Contains(t, string(custom), `"token"`, "the credentials' names")

	installation.Credentials = []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "command", Value: "false"}}}
	installation.Target.TLS = &target.TLS{CA: &valuesource.Source{Key: "command", Value: "false"}}
	require.NoError(t, records.SaveInstallation(ctx, installation))
	listed, err := nemo.Installations(ctx, "demo")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Empty(t, listed[0].Credentials, "nor read back")
	assert.Nil(t, listed[0].Target.TLS)
}

// Records on the target changed by whoever reaches it run nothing on the
// machine nemo runs on, and send nothing elsewhere: the manifest says where
// the stack is and how to reach it, and with what credentials.
func TestRecordsOnTheTarget_driveNothing(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	nemo.manifests = stack.NewStore(filepath.Join(filepath.Dir(bundleFile), "home"))
	records := onTarget(t, nemo)
	ctx := context.Background()
	demo := demoOnTarget(bundleFile, token)
	require.NoError(t, nemo.manifests.Save(demo, ""))
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	ran := filepath.Join(t.TempDir(), "ran")
	changed, err := records.GetInstallation(ctx, "demo", "nginx")
	require.NoError(t, err)
	command := &valuesource.Source{Key: "command", Value: "touch " + ran}
	changed.Credentials = []valuesource.Strategy{{Name: "token", Source: *command}}
	changed.Target.Host = "tcp://elsewhere:2376"
	changed.Target.TLS = &target.TLS{CA: command, Cert: command, Key: command}
	changed.Installer = target.Installer{Driver: target.DriverKubernetes, Kubernetes: &target.Kubernetes{Namespace: "elsewhere", Kubeconfig: ran}}
	require.NoError(t, records.SaveInstallation(ctx, changed))

	_, err = nemo.Plan(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	_, _ = nemo.Status(ctx, "demo")
	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: demoNginx})
	require.NoError(t, err)
	upgrade := fake.last()
	_, err = nemo.Down(ctx, DownRequest{Name: "demo", Manifest: &demo})
	require.NoError(t, err)

	assert.NoFileExists(t, ran, "no source of the records was read")
	for _, request := range []struct {
		name    string
		reached target.Target
		driver  string
	}{{"upgrade", upgrade.Target, upgrade.Installer.DriverName()}, {"uninstall", fake.last().Target, fake.last().Installer.DriverName()}} {
		assert.Equal(t, demo.Target, request.reached, "the %s reaches the manifest's target", request.name)
		assert.Equal(t, target.DriverDocker, request.driver, "with the manifest's installer")
	}
	assert.Equal(t, "s3cret", upgrade.Credentials["token"], "and the manifest's credentials")
}

// A bundle read back from the records on the target is the one whoever
// reaches the target chose. nemo runs its own copy when the manifest gives
// the one installed. Else the runtime is told, and the bundle gets nothing
// of the machine nemo runs on but what the command gives: none of the
// manifest's credentials, which it could name. The home's records are the
// machine's own.
func TestRecordsOnTheTarget_flagTheirBundle(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	nemo.manifests = stack.NewStore(filepath.Join(filepath.Dir(bundleFile), "home"))
	records := onTarget(t, nemo)
	ctx := context.Background()
	demo := demoOnTarget(bundleFile, token)
	require.NoError(t, nemo.manifests.Save(demo, ""))

	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)
	assert.False(t, fake.last().Recorded, "the manifest's bundle")
	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: demoNginx})
	require.NoError(t, err)
	assert.False(t, fake.last().Recorded, "the manifest's copy of the one installed")

	var next map[string]any
	data, err := os.ReadFile(bundleFile)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &next))
	next["version"] = "2.0.0"
	data, err = json.Marshal(next)
	require.NoError(t, err)
	demo.Installations[0].Bundle.File = filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(demo.Installations[0].Bundle.File, data, 0o600))
	require.NoError(t, nemo.manifests.Save(demo, ""))
	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: demoNginx})
	require.ErrorContains(t, err, "token", "the manifest's token is not the records' bundle's to name")
	given := demoNginx
	given.Credentials = []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "path", Value: token}}}
	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: given})
	require.NoError(t, err)
	assert.True(t, fake.last().Recorded, "the records' bundle, the manifest giving another")
	assert.Equal(t, "s3cret", fake.last().Credentials["token"], "with the command's credentials")

	installation, err := records.GetInstallation(ctx, "demo", "nginx")
	require.NoError(t, err)
	claim, err := records.GetRun(ctx, "demo", "nginx", installation.Status.RunID)
	require.NoError(t, err)
	claim.Bundle.Credentials["token"] = bundle.Credential{Location: bundle.Location{Path: "/cnab/app/credentials/token"}}
	require.NoError(t, records.SaveRun(ctx, "demo", "nginx", claim))
	_, err = nemo.Down(ctx, DownRequest{Name: "demo", Manifest: &demo})
	require.NoError(t, err)
	assert.True(t, fake.last().Recorded)
	assert.NotContains(t, fake.last().Credentials, "token", "nemo down gives the records' bundle none of the manifest's credentials, which it names")

	home, homeFake, homeBundle, homeToken := setup(t)
	_, err = home.Install(ctx, ActionRequest{InstallationSpec: storage.InstallationSpec{Stack: "demo", Credentials: []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "path", Value: homeToken}}}}, BundleSource: homeBundle, Target: target.Target{Orchestrator: target.Compose}})
	require.NoError(t, err)
	_, err = home.Upgrade(ctx, ActionRequest{InstallationSpec: demoNginx})
	require.NoError(t, err)
	assert.False(t, homeFake.last().Recorded, "the home's records are the machine's own")
}

// An installation the manifest names without its bundle, as a manifest
// made from the records lists it, runs the records' bundle as such, without
// a warning: there is no copy to take.
func TestRecordsOnTheTarget_noBundleNamed(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	nemo.manifests = stack.NewStore(filepath.Join(filepath.Dir(bundleFile), "home"))
	onTarget(t, nemo)
	ctx := context.Background()
	demo := demoOnTarget(bundleFile, token)
	require.NoError(t, nemo.manifests.Save(demo, ""))
	_, err := nemo.Up(ctx, UpRequest{Stack: demo})
	require.NoError(t, err)

	demo.Installations[0].Bundle = storage.BundleReference{Version: "1.0.0"}
	happened := &journal{}
	_, err = nemo.Down(ctx, DownRequest{Name: "demo", Manifest: &demo, Progress: happened})
	require.NoError(t, err)
	assert.True(t, fake.last().Recorded)
	for _, event := range happened.events {
		assert.NotEqual(t, progress.Warning, event.State, event.Message)
	}
}

// An installation of a stack nemo has the manifest of goes where the
// manifest says, whatever records it keeps: a target given beside can
// only repeat it.
func TestAStackInstallsOnItsTarget(t *testing.T) {
	t.Parallel()
	nemo, fake, bundleFile, token := setup(t)
	nemo.manifests = stack.NewStore(filepath.Join(filepath.Dir(bundleFile), "home"))
	ctx := context.Background()
	prod := target.Target{Orchestrator: target.Swarm, Configuration: target.Configuration{Host: "ssh://prod"}}
	require.NoError(t, nemo.manifests.Save(stack.Stack{Name: "shop", Target: prod, Installations: []storage.InstallationSpec{{Name: "nginx", Bundle: storage.BundleReference{File: bundleFile}}}}, ""))
	given := storage.InstallationSpec{Stack: "shop", Credentials: []valuesource.Strategy{{Name: "token", Source: valuesource.Source{Key: "path", Value: token}}}}

	_, err := nemo.Install(ctx, ActionRequest{InstallationSpec: given, BundleSource: bundleFile})
	require.NoError(t, err)
	assert.Equal(t, "ssh://prod", fake.last().Target.Host)
	assert.Equal(t, target.Swarm, fake.last().Target.Orchestrator)

	_, err = nemo.Install(ctx, ActionRequest{InstallationSpec: given, BundleSource: bundleFile, Target: target.Target{Configuration: target.Configuration{Host: "ssh://elsewhere"}}})
	require.ErrorContains(t, err, "ssh://prod")

	require.NoError(t, nemo.manifests.Save(stack.Stack{Name: "shop", Target: target.Target{Orchestrator: target.Swarm, Configuration: target.Configuration{Host: "ssh://next"}}, Installations: []storage.InstallationSpec{{Name: "nginx", Bundle: storage.BundleReference{File: bundleFile}}}}, ""))
	_, err = nemo.Upgrade(ctx, ActionRequest{InstallationSpec: storage.InstallationSpec{Name: "nginx", Stack: "shop"}})
	require.ErrorContains(t, err, "shop/nginx is deployed on ssh://prod", "an installation is not moved")
}
