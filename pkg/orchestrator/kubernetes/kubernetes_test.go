package kubernetes_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/kubernetes"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/source"
	"github.com/sntns/nemo/pkg/target"
)

const kubeconfigYAML = `apiVersion: v1
kind: Config
current-context: staging
clusters:
- {name: a, cluster: {server: "https://staging.example.com:6443"}}
- {name: b, cluster: {server: "https://prod.example.com:6443"}}
users:
- {name: ci, user: {token: t0ken}}
- {name: aws, user: {exec: {apiVersion: client.authentication.k8s.io/v1, command: aws, interactiveMode: Never}}}
contexts:
- {name: staging, context: {cluster: a, user: ci}}
- {name: prod, context: {cluster: b, user: ci}}
- {name: eks, context: {cluster: b, user: aws}}
`

// newPluginConfig returns what the orchestrator is opened with, when that is the block
// target.kubernetes of the manifest.
func newPluginConfig(settings string) plugin.Config {
	return plugin.Config{
		Settings: plugin.Settings{
			Place: "target.kubernetes",
			JSON:  json.RawMessage(settings),
		},
		ValueStore: &source.HostStore{},
		Events:     event.Discard,
	}
}

// openWithKubeconfig opens the orchestrator on a fake cluster, with a kubeconfig that is
// given by its content.
func openWithKubeconfig(t *testing.T, kubeconfig string) *kubernetes.Orchestrator {
	t.Helper()
	settings, err := json.Marshal(map[string]any{
		"kubeconfig": map[string]string{"value": kubeconfig},
	})
	if err != nil {
		t.Fatal(err)
	}
	fakeClient := fake.NewClientset(&corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: metav1.NamespaceSystem,
			UID:  "5f0c-kube-system",
		},
	})
	kubernetesOrchestrator, err := kubernetes.New(newPluginConfig(string(settings)), kubernetes.WithClient(fakeClient))
	if err != nil {
		t.Fatal(err)
	}
	return kubernetesOrchestrator
}

func TestOrchestrator(t *testing.T) {
	orchestratortest.TestOrchestrator(t, func(t *testing.T) orchestratortest.Harness {
		return orchestratortest.Harness{
			Open: func(string) orchestrator.Orchestrator {
				return openWithKubeconfig(t, kubeconfigYAML)
			},
		}
	})
}

func TestGetIdentity(t *testing.T) {
	identity, err := openWithKubeconfig(t, kubeconfigYAML).GetIdentity(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	expectedIdentity := target.Identity{Kind: "kubernetes", ID: "5f0c-kube-system"}
	if identity != expectedIdentity {
		t.Errorf("expected %v, got %v", expectedIdentity, identity)
	}
}

func TestOpenErrors(t *testing.T) {
	testCases := []struct {
		name          string
		config        plugin.Config
		expectedError string
	}{
		{
			name:          "the host of a Docker",
			config:        plugin.Config{Endpoint: target.Endpoint{Host: "tcp://vm1:2376"}},
			expectedError: "target.host: only for a Docker target: for Kubernetes, set kubeconfig and context in the settings of the orchestrator (target.kubernetes in a manifest)",
		},
		{
			name:          "a docker context",
			config:        plugin.Config{Endpoint: target.Endpoint{Context: "staging"}},
			expectedError: "target.context: only for a Docker target: for Kubernetes, set kubeconfig and context in the settings of the orchestrator (target.kubernetes in a manifest)",
		},
		{
			// It would be the machine's own cluster in its place.
			name:          "a misspelt key",
			config:        newPluginConfig(`{"contexts":"prod"}`),
			expectedError: "contexts",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := kubernetes.Open(testCase.config)
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected an invalid setting, got %v", err)
			}
			if !strings.Contains(err.Error(), testCase.expectedError) {
				t.Errorf("expected an error with %q, got %v", testCase.expectedError, err)
			}
		})
	}
}

func TestReadAddress(t *testing.T) {
	kubeconfigPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(kubeconfigPath, []byte(kubeconfigYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfigPath)
	for _, test := range []struct {
		name            string
		settings        string
		expectedContext string
	}{
		{
			name:            "the context that kubectl uses",
			settings:        `{}`,
			expectedContext: "staging",
		},
		{
			name:            "the context of the manifest",
			settings:        `{"context":"prod"}`,
			expectedContext: "prod",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			kubernetesOrchestrator, err := kubernetes.New(newPluginConfig(test.settings))
			if err != nil {
				t.Fatal(err)
			}
			address, err := kubernetesOrchestrator.ReadAddress()
			if err != nil {
				t.Fatal(err)
			}
			if address != (target.Address{Context: test.expectedContext}) {
				t.Errorf("expected the context %s, got %s", test.expectedContext, address)
			}
		})
	}
}
