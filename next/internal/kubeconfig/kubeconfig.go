// Package kubeconfig reads the cluster that the settings of a plugin name.
package kubeconfig

import (
	"github.com/cnabio/cnab-go/valuesource"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// Settings are the keys that name a cluster.
type Settings struct {
	// Kubeconfig is where the kubeconfig is read; by default, where kubectl
	// reads it.
	Kubeconfig *valuesource.Source `json:"kubeconfig,omitempty"`
	// Context is one of its contexts; by default, the current one.
	Context string `json:"context,omitempty"`
}

// LoadClientConfig reads the kubeconfig of the settings.
func (s Settings) LoadClientConfig(pluginConfig plugin.Config) (clientcmd.ClientConfig, error) {
	overrides := &clientcmd.ConfigOverrides{CurrentContext: s.Context}
	if s.Kubeconfig == nil {
		loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
		return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides), nil
	}

	kubeconfigText, err := pluginConfig.ValueStore.Resolve(s.Kubeconfig.Key, s.Kubeconfig.Value)
	if err != nil {
		return nil, errdefs.NewInvalidFieldError(pluginConfig.Settings.Place+".kubeconfig", "%v", err)
	}
	loadedKubeconfig, err := clientcmd.Load([]byte(kubeconfigText))
	if err != nil {
		return nil, errdefs.NewInvalidFieldError(pluginConfig.Settings.Place+".kubeconfig", "%v", err)
	}
	return clientcmd.NewNonInteractiveClientConfig(*loadedKubeconfig, s.Context, overrides, nil), nil
}

// NewClient returns a client of the cluster of the settings.
func (s Settings) NewClient(pluginConfig plugin.Config) (kubernetes.Interface, error) {
	clientConfig, err := s.LoadClientConfig(pluginConfig)
	if err != nil {
		return nil, err
	}
	restConfig, err := clientConfig.ClientConfig()
	if err != nil {
		return nil, errdefs.NewInvalidFieldError(pluginConfig.Settings.Place+".kubeconfig", "%v", err)
	}
	return kubernetes.NewForConfig(restConfig)
}
