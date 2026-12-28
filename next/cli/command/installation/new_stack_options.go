package installation

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"reflect"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// kubernetesName is the name of the orchestrator and of the driver that use a cluster.
const kubernetesName = "kubernetes"

// newStackOptions are the flags on the stack that nemo installation install creates.
type newStackOptions struct {
	orchestrator  string
	host          string
	dockerContext string
	images        string
	driver        string
	kubeconfig    string
	kubeContext   string
	namespace     string
}

func (o *newStackOptions) AddFlags(flags *pflag.FlagSet) {
	flags.StringVar(&o.orchestrator, "orchestrator", "", "create the stack if it does not exist, with this `ORCHESTRATOR`: compose, swarm or kubernetes")
	flags.StringVar(&o.host, "host", "", "the `ADDRESS` of the Docker engine of a stack to create, such as ssh://user@server (default: the one of the current docker context)")
	flags.StringVar(&o.dockerContext, "context", "", "the docker `CONTEXT` of a stack to create")
	flags.StringVar(&o.images, "images", "", "how the images reach the target of a stack to create, `HOW`: registry, the target pulls them (default), or load, nemo loads them into it")
	flags.StringVar(&o.driver, "driver", "", "what runs the installers of a stack to create, `DRIVER`: docker (default) or kubernetes")
	flags.StringVar(&o.kubeconfig, "kubeconfig", "", "the kubeconfig `FILE` of a stack to create, for its orchestrator and its driver (default: the one that kubectl uses)")
	flags.StringVar(&o.kubeContext, "kube-context", "", "the `CONTEXT` of the kubeconfig of a stack to create")
	flags.StringVar(&o.namespace, "namespace", "", "the `NAMESPACE` where --driver kubernetes runs the installers of a stack to create")
}

// NewManifest returns the manifest of a new stack, without installations.
func (o *newStackOptions) NewManifest(stackName string) (*manifest.Manifest, error) {
	isKubernetesUsed := o.orchestrator == kubernetesName || o.driver == kubernetesName
	if o.kubeconfig != "" && !isKubernetesUsed {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "--kubeconfig is only for --orchestrator kubernetes or --driver kubernetes")
	}
	if o.kubeContext != "" && !isKubernetesUsed {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "--kube-context is only for --orchestrator kubernetes or --driver kubernetes")
	}
	if o.namespace != "" && o.driver != kubernetesName {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "--namespace is only for --driver kubernetes")
	}

	newManifest := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Name:          stackName,
		Target: manifest.Target{
			Orchestrator: o.orchestrator,
			Host:         o.host,
			Context:      o.dockerContext,
			Images:       o.images,
		},
		Installer: manifest.Installer{Driver: o.driver},
	}

	clusterSettings := map[string]any{}
	if o.kubeconfig != "" {
		// The manifest is saved, then read from another folder.
		kubeconfigPath, err := filepath.Abs(o.kubeconfig)
		if err != nil {
			return nil, err
		}
		clusterSettings["kubeconfig"] = map[string]string{"path": kubeconfigPath}
	}
	if o.kubeContext != "" {
		clusterSettings["context"] = o.kubeContext
	}
	if o.orchestrator == kubernetesName && len(clusterSettings) > 0 {
		targetSettings, err := json.Marshal(clusterSettings)
		if err != nil {
			return nil, err
		}
		newManifest.Target.Settings = map[string]json.RawMessage{kubernetesName: targetSettings}
	}
	if o.namespace != "" {
		clusterSettings["namespace"] = o.namespace
	}
	if o.driver == kubernetesName && len(clusterSettings) > 0 {
		installerSettings, err := json.Marshal(clusterSettings)
		if err != nil {
			return nil, err
		}
		newManifest.Installer.Settings = map[string]json.RawMessage{kubernetesName: installerSettings}
	}
	return newManifest, nil
}

// CheckExistingStack refuses the flags that differ from the manifest of a stack that exists.
// After a failure, the same command runs again, and finds the stack that it created.
func (o *newStackOptions) CheckExistingStack(stackManifest *manifest.Manifest) error {
	stackName := stackManifest.Name
	if o.orchestrator != "" && o.orchestrator != stackManifest.Target.Orchestrator {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with --orchestrator %s: --orchestrator %s is only for a new stack", stackName, stackManifest.Target.Orchestrator, o.orchestrator)
	}
	if o.host != "" && o.host != stackManifest.Target.Host {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another host: --host is only for a new stack", stackName)
	}
	if o.dockerContext != "" && o.dockerContext != stackManifest.Target.Context {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another docker context: --context is only for a new stack", stackName)
	}
	existingImages := cmp.Or(stackManifest.Target.Images, target.ImagesRegistry)
	if o.images != "" && o.images != existingImages {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another target.images: --images is only for a new stack", stackName)
	}
	if o.driver != "" && o.driver != stackManifest.Installer.DriverName() {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another installer.driver: --driver is only for a new stack", stackName)
	}
	if o.kubeconfig == "" && o.kubeContext == "" && o.namespace == "" {
		return nil
	}

	expectedOptions := *o
	expectedOptions.orchestrator = stackManifest.Target.Orchestrator
	expectedOptions.driver = stackManifest.Installer.DriverName()
	expectedManifest, err := expectedOptions.NewManifest(stackName)
	if err != nil {
		return err
	}
	hasExpectedSettings := hasSettings(stackManifest.Target.Settings, expectedManifest.Target.Settings) &&
		hasSettings(stackManifest.Installer.Settings, expectedManifest.Installer.Settings)
	if !hasExpectedSettings {
		return errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with other Kubernetes settings: --kubeconfig, --kube-context and --namespace are only for a new stack", stackName)
	}
	return nil
}

// hasSettings is true if the kubernetes block has all the expected keys, with their values.
func hasSettings(settings, expectedSettings map[string]json.RawMessage) bool {
	if expectedSettings[kubernetesName] == nil {
		return true
	}
	var kubernetesSettings, expectedKubernetesSettings map[string]any
	if json.Unmarshal(expectedSettings[kubernetesName], &expectedKubernetesSettings) != nil {
		return false
	}
	if settings[kubernetesName] != nil && json.Unmarshal(settings[kubernetesName], &kubernetesSettings) != nil {
		return false
	}
	for key, expectedValue := range expectedKubernetesSettings {
		if !reflect.DeepEqual(kubernetesSettings[key], expectedValue) {
			return false
		}
	}
	return true
}
