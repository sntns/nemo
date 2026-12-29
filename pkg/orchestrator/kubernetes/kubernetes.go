// Package kubernetes is the orchestrator that nemo uses when the target is a
// Kubernetes cluster. It only identifies the cluster and says how an installer
// reaches it, for the bundles that have an installer of their own. It has no
// networks and no volumes, and gill does not deploy there, so the plan refuses
// the bundles that nemo built.
package kubernetes

import (
	"context"
	"fmt"
	"sync"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sntns/nemo/internal/kubeconfig"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// Name is the orchestrator's name in a manifest.
const Name = "kubernetes"

// Orchestrator works on the cluster that a kubeconfig names.
type Orchestrator struct {
	config plugin.Config
	// clusterSettings is the block target.kubernetes of the manifest.
	clusterSettings kubeconfig.Settings

	mu     sync.Mutex
	client kubernetes.Interface
}

var (
	_ orchestrator.Orchestrator  = (*Orchestrator)(nil)
	_ orchestrator.AddressReader = (*Orchestrator)(nil)
)

// Option changes how New opens an orchestrator.
type Option func(*Orchestrator)

// WithClient sets the client of the cluster, in place of that of the kubeconfig.
func WithClient(client kubernetes.Interface) Option {
	return func(cluster *Orchestrator) { cluster.client = client }
}

// Open returns the orchestrator of a stack. It connects to the cluster at the
// first call that needs it.
func Open(config plugin.Config) (orchestrator.Orchestrator, error) {
	return New(config)
}

// New is Open for a test, which gives its own client with WithClient.
func New(config plugin.Config, options ...Option) (*Orchestrator, error) {
	if config.Endpoint.Host != "" {
		return nil, errdefs.NewInvalidFieldError("target.host", "only for a Docker target: for Kubernetes, set kubeconfig and context in the settings of the orchestrator (target.kubernetes in a manifest)")
	}
	if config.Endpoint.Context != "" {
		return nil, errdefs.NewInvalidFieldError("target.context", "only for a Docker target: for Kubernetes, set kubeconfig and context in the settings of the orchestrator (target.kubernetes in a manifest)")
	}
	cluster := &Orchestrator{config: config}
	if err := config.Settings.Decode(&cluster.clusterSettings); err != nil {
		return nil, err
	}
	for _, option := range options {
		option(cluster)
	}
	return cluster, nil
}

// connect returns the client of the cluster. It creates the client at the first
// call.
func (cluster *Orchestrator) connect() (kubernetes.Interface, error) {
	cluster.mu.Lock()
	defer cluster.mu.Unlock()
	if cluster.client != nil {
		return cluster.client, nil
	}
	client, err := cluster.clusterSettings.NewClient(cluster.config)
	if err != nil {
		return nil, err
	}
	cluster.client = client
	return cluster.client, nil
}

// ReadAddress returns the context of the kubeconfig: that of the settings, or else the one
// that kubectl uses.
func (cluster *Orchestrator) ReadAddress() (target.Address, error) {
	if cluster.clusterSettings.Context != "" {
		return target.Address{Context: cluster.clusterSettings.Context}, nil
	}
	clientConfig, err := cluster.clusterSettings.LoadClientConfig(cluster.config)
	if err != nil {
		return target.Address{}, err
	}
	kubeconfigFile, err := clientConfig.RawConfig()
	if err != nil {
		return target.Address{}, errdefs.NewInvalidFieldError(cluster.config.Settings.Place, "%v", err)
	}
	return target.Address{Context: kubeconfigFile.CurrentContext}, nil
}

// Capabilities reports that the target has no Docker.
func (cluster *Orchestrator) Capabilities() target.Capabilities { return target.Capabilities{} }

// GetIdentity returns the UID of the namespace kube-system, which OpenTelemetry
// also takes as the ID of a cluster (k8s.cluster.uid).
func (cluster *Orchestrator) GetIdentity(ctx context.Context) (target.Identity, error) {
	client, err := cluster.connect()
	if err != nil {
		return target.Identity{}, err
	}
	systemNamespace, err := client.CoreV1().Namespaces().Get(ctx, metav1.NamespaceSystem, metav1.GetOptions{})
	if err != nil {
		return target.Identity{}, fmt.Errorf("reading the ID of the Kubernetes cluster: %w", err)
	}
	return target.Identity{Kind: Name, ID: string(systemNamespace.UID)}, nil
}

// Close does nothing: the client of Kubernetes has no connection to close.
func (cluster *Orchestrator) Close() error { return nil }
