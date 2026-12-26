package recovery_test

import (
	"context"
	"testing"
	"time"

	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/internal/recovery"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

const apiJSON = `{
	"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
	"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/api:1.4.0-installer"}],
	"definitions": {"text": {"type": "string"}, "secret": {"type": "string", "writeOnly": true}},
	"parameters": {"password": {"definition": "secret", "destination": {"env": "PASSWORD"}}},
	"outputs": {"state": {"definition": "text", "path": "/cnab/app/outputs/state"}}
}`

var testTargetID = target.Identity{Kind: "swarm", ID: "one"}

// unreadableDriver lists the run objects of its target, and cannot read how they
// ended.
type unreadableDriver struct {
	driver.Driver
	waitError error
}

func (d unreadableDriver) Wait(context.Context, driver.RunReference, map[string]string) (driver.Exit, error) {
	return driver.Exit{}, d.waitError
}

// testStack is the stack shop, with one installation, api, and a Recoverer that acts
// on fakes.
type testStack struct {
	recoverer  recovery.Recoverer
	fakeDriver *drivertest.FakeDriver
	events     *event.Recorder
	apiBundle  load.Bundle
}

// newTestStack returns a stack whose records are empty.
func newTestStack(t *testing.T) *testStack {
	t.Helper()
	shopManifest := &manifest.Manifest{
		Name: "shop",
		Installations: []manifest.Installation{
			{
				Name:       "api",
				Parameters: map[string]manifest.Value{"password": manifest.NewLiteralValue("hunter2")},
			},
		},
	}
	fakeDriver := drivertest.NewFakeDriver()
	events := &event.Recorder{}
	eventBus := bus.New(events, "shop", "up", time.Now)
	return &testStack{
		recoverer: recovery.Recoverer{
			Manifest:      shopManifest,
			TargetID:      testTargetID,
			Recorder:      store.NewRecorder(nil, nil, 10, time.Now),
			Runner:        runner.Runner{Driver: fakeDriver, Events: eventBus},
			Events:        eventBus,
			BundleLoader:  load.BundleLoader{Manifest: shopManifest, Events: events},
			InputResolver: inputs.Resolver{Manifest: shopManifest, Sources: &host.SecretStore{}},
			OperationBuilder: operation.Builder{
				Manifest: shopManifest,
				TargetID: testTargetID,
				Events:   eventBus,
				Access: func() (target.Access, error) {
					return target.Access{Secrets: [][]byte{[]byte("k3y")}}, nil
				},
			},
			Now: time.Now,
		},
		fakeDriver: fakeDriver,
		events:     events,
		apiBundle:  newBundle(t, "sha256:aa", apiJSON),
	}
}

// newInstalledStack returns a stack whose api was installed by the run 01INSTALLED.
func newInstalledStack(t *testing.T) *testStack {
	t.Helper()
	stack := newTestStack(t)
	stack.recordRun(t, "01INSTALLED", records.ActionInstall)
	return stack
}

func newBundle(t *testing.T, digest, bundleJSON string) load.Bundle {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", digest, []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

// newManifestBundles returns what the command has loaded: api, with this bundle.
func newManifestBundles(bundle load.Bundle) load.ManifestBundles {
	return load.ManifestBundles{
		Bundles: map[string]load.RenderedBundle{"api": {Bundle: bundle}},
	}
}

// recordPendingRun records a run of api on a target, whose end is not recorded.
func (s *testStack) recordPendingRun(t *testing.T, runID, action string, targetID records.TargetID, installerStarted bool) {
	t.Helper()
	pendingRun := records.PendingRun{
		ID:     runID,
		Action: action,
		Target: targetID,
		Bundle: s.apiBundle.ToRecord(),
		Inputs: records.Inputs{
			Parameters: map[string]records.InputValue{"level": records.NewPlainInput("info")},
		},
	}
	if err := s.recoverer.Recorder.RecordRunStart(t.Context(), "api", pendingRun, s.apiBundle.JSON); err != nil {
		t.Fatal(err)
	}
	if !installerStarted {
		return
	}
	if err := s.recoverer.Recorder.RecordInstallerStarted(t.Context(), "api"); err != nil {
		t.Fatal(err)
	}
}

// recordRun records a run of api that succeeded.
func (s *testStack) recordRun(t *testing.T, runID, action string) {
	t.Helper()
	s.recordPendingRun(t, runID, action, testTargetID, true)
	_, err := s.recoverer.Recorder.RecordRunEnd(t.Context(), "api", store.RunResult{Status: records.Succeeded})
	if err != nil {
		t.Fatal(err)
	}
}

// removeRecordedBundles removes every bundle.json from the records.
func (s *testStack) removeRecordedBundles(t *testing.T) {
	t.Helper()
	err := s.recoverer.Recorder.Update(t.Context(), func(stackRecords *records.StackRecords) {
		stackRecords.Bundles = nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (s *testStack) recordedAPI() *records.Installation {
	return s.recoverer.Recorder.StackRecords().Installations["api"]
}

// newRunObject returns the run object of an upgrade of api that ended.
func newRunObject(runID string) driver.RunObject {
	return driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "api",
			RunID:        runID,
			Target:       testTargetID,
		},
		Action:    records.ActionUpgrade,
		Modifies:  true,
		State:     driver.StateExited,
		CreatedAt: time.Now(),
	}
}
