package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	kubernetesdriver "github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	kubernetestarget "github.com/sntns/nemo/next/pkg/orchestrator/kubernetes"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/source"
	"github.com/sntns/nemo/next/pkg/status"
)

const manifestOnCluster = `
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
installer:
  driver: kubernetes
  kubernetes:
    namespace: nemo
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
credentials:
  - name: kubeconfig
    source:
      value: kubeconfig of the cluster
installations:
  - name: ingress
    bundle:
      version: 1.0.0
`

const manifestOnClusterWithLegacy = manifestOnCluster + `
  - name: legacy
    bundle:
      version: 1.0.0
`

// clusterWorld is an engine whose target is a cluster. Its installers run in the cluster
// too, and it has no plugin for a Docker.
type clusterWorld struct {
	engine   *Engine
	cluster  *kubesim.Cluster
	registry *fakeRegistry
	mutex    sync.Mutex
	actions  []string
}

func newClusterWorld(t *testing.T) *clusterWorld {
	t.Helper()
	world := &clusterWorld{
		cluster: kubesim.New(t),
		registry: &fakeRegistry{
			bundles: map[string]load.Bundle{},
			digests: map[string]bundle.PulledBundle{},
		},
	}
	// The identity of a cluster is the UID of this namespace.
	systemNamespace := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: metav1.NamespaceSystem,
			UID:  "5f0c-kube-system",
		},
	}
	_, err := world.cluster.Client.CoreV1().Namespaces().Create(t.Context(), systemNamespace, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(
		WithPlugins(Plugins{
			Drivers: driver.Factories{
				kubernetesdriver.Name: func(config plugin.Config) (driver.Driver, error) {
					return kubernetesdriver.New(config,
						kubernetesdriver.WithClient(world.cluster.Client),
						kubernetesdriver.WithPodLogOpener(world.cluster.Logs),
						kubernetesdriver.WithPollInterval(5*time.Millisecond),
					)
				},
			},
			Bundles:    bundle.NewStaticFactory(world.registry),
			ValueStore: &source.HostStore{},
			Orchestrators: orchestrator.Factories{
				kubernetestarget.Name: func(config plugin.Config) (orchestrator.Orchestrator, error) {
					return kubernetestarget.New(config, kubernetestarget.WithClient(world.cluster.Client))
				},
			},
			Records: records.BackendFactories{file.Scheme: file.Open},
		}),
		WithHome(t.TempDir()),
	)
	if err != nil {
		t.Fatal(err)
	}
	world.engine = engine
	return world
}

// pushClusterBundle pushes a bundle that takes the kubeconfig as a credential. The extra
// fields are added to its bundle.json.
func (w *clusterWorld) pushClusterBundle(t *testing.T, bundleName string, extraFields map[string]any) {
	t.Helper()
	repository := "registry.example.com/shop/" + bundleName
	bundleAddress := "docker://" + repository + ":1.0.0"
	installerImage := repository + ":1.0.0-installer"
	document := decodeBundleDocument(t, `{
		"schemaVersion": "1.2.0",
		"name": "`+bundleName+`",
		"version": "1.0.0",
		"invocationImages": [
			{
				"imageType": "docker",
				"image": "`+installerImage+`",
				"contentDigest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			}
		],
		"definitions": {
			"string": {"type": "string"}
		},
		"credentials": {
			"kubeconfig": {
				"path": "/home/nonroot/.kube/config",
				"required": true
			}
		},
		"outputs": {
			"url": {
				"definition": "string",
				"path": "/cnab/app/outputs/url",
				"applyTo": ["install", "upgrade"]
			}
		},
		"actions": {
			"io.cnab.status": {"modifies": false}
		}
	}`)
	for fieldName, fieldValue := range extraFields {
		document[fieldName] = fieldValue
	}
	bundleJSON, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	bundleDigest := computeDigest(bundleJSON)
	decodedBundle, err := load.DecodeBundle(bundleAddress, repository, bundleDigest, bundleJSON)
	if err != nil {
		t.Fatal(err)
	}
	w.registry.bundles[bundleAddress] = decodedBundle
	w.registry.digests[repository+"@"+bundleDigest] = bundle.PulledBundle{
		Address: bundleAddress,
		Digest:  bundleDigest,
		JSON:    bundleJSON,
	}

	w.cluster.RegisterProgram(installerImage, func(_ context.Context, process *kubesim.Process) int {
		w.mutex.Lock()
		defer w.mutex.Unlock()
		if string(process.Files["/home/nonroot/.kube/config"]) != "kubeconfig of the cluster" {
			process.PrintLine("no kubeconfig")
			return 1
		}
		for variableName := range process.Env {
			if strings.HasPrefix(variableName, "DOCKER_") {
				process.PrintLine("given %s", variableName)
				return 1
			}
		}
		action := process.Env["CNAB_ACTION"]
		w.actions = append(w.actions, action+" "+bundleName)
		if action == status.Action {
			process.WriteOutput("/cnab/app/outputs/status", []byte(`{"status":"Ready"}`))
			return 0
		}
		process.WriteOutput("/cnab/app/outputs/url", []byte("https://"+bundleName+".example.com"))
		return 0
	})
}

// checkActions checks what ran since the last check. Installations that do not depend on
// each other run at once: the actions are sorted.
func (w *clusterWorld) checkActions(t *testing.T, expectedActions ...string) {
	t.Helper()
	w.mutex.Lock()
	defer w.mutex.Unlock()
	slices.Sort(w.actions)
	if !slices.Equal(w.actions, expectedActions) {
		t.Fatalf("expected %v, got %v", expectedActions, w.actions)
	}
	w.actions = nil
}

func TestStackOnCluster(t *testing.T) {
	world := newClusterWorld(t)
	world.pushClusterBundle(t, "ingress", nil)
	world.pushClusterBundle(t, "legacy", nil)
	shop := Stack{Manifest: decodeManifest(t, manifestOnClusterWithLegacy)}

	// A plan runs nothing.
	upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(upPlan.Nodes) != 2 {
		t.Fatalf("expected two installs, got %s", upPlan)
	}
	world.checkActions(t)

	// A first up installs, and a second one upgrades.
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.checkActions(t, "install ingress", "install legacy")
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.checkActions(t, "upgrade ingress", "upgrade legacy")
	stackRecords, _, err := world.engine.GetRecords(t.Context(), shop)
	if err != nil {
		t.Fatal(err)
	}
	if got := stackRecords.Installations["legacy"].LastAppliedRun.Target.ID; got != "5f0c-kube-system" {
		t.Fatalf("expected legacy recorded on the cluster 5f0c-kube-system, got %q", got)
	}

	// The bundles say their status.
	for _, installationName := range []string{"ingress", "legacy"} {
		result, err := world.engine.Invoke(t.Context(), shop, installationName, status.Action, InvokeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(result.Outputs[status.Output]); !strings.Contains(got, "Ready") {
			t.Fatalf("expected %s to be Ready, got %q", installationName, got)
		}
	}
	world.checkActions(t, "io.cnab.status ingress", "io.cnab.status legacy")

	// An installation that the manifest does not list any more is uninstalled.
	shop.Manifest = decodeManifest(t, manifestOnCluster)
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.checkActions(t, "uninstall legacy", "upgrade ingress")

	// A down uninstalls the other.
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.checkActions(t, "uninstall ingress")
}

func TestUpUnsupportedBundleOnCluster(t *testing.T) {
	tests := []struct {
		name            string
		extraFieldsJSON string
		expectedError   string
	}{
		{
			name: "bundle that nemo built",
			extraFieldsJSON: `{
				"custom": {
					"io.nemo.contract": 2,
					"io.nemo.compose": {
						"schemaVersion": "1.0.0",
						"compose": [
							{
								"config": {
									"services": {
										"web": {"image": "web"}
									}
								}
							}
						]
					}
				}
			}`,
			expectedError: "the bundle was built by nemo, and the installer of nemo cannot deploy to a kubernetes target yet",
		},
		{
			name: "bundle that requires a Docker",
			extraFieldsJSON: `{
				"requiredExtensions": ["io.cnab.docker"],
				"custom": {
					"io.cnab.docker": {}
				}
			}`,
			expectedError: "the bundle requires io.cnab.docker, but a kubernetes target has no Docker",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newClusterWorld(t)
			world.pushClusterBundle(t, "ingress", nil)
			world.pushClusterBundle(t, "web", decodeBundleDocument(t, tc.extraFieldsJSON))
			manifestYAML := manifestOnCluster + `
  - name: web
    bundle:
      version: 1.0.0
`

			_, err := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, manifestYAML)}, UpOptions{})
			if !errors.Is(err, errdefs.ErrUnsupported) {
				t.Fatalf("expected ErrUnsupported, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			world.checkActions(t)
		})
	}
}
