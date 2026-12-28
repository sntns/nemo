package load

import (
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// Renderer finds what a bundle that nemo built deploys: ComposeRenderer.
type Renderer interface {
	Render(request RenderRequest) (BundleResources, error)
}

// RenderRequest is what a bundle is rendered from.
type RenderRequest struct {
	StackName string
	Bundle    Bundle
	// Networks and Volumes are those that the manifest lists.
	Networks map[string]manifest.Network
	Volumes  map[string]manifest.Volume
	// VolumeTypes are the drivers that the target has for each type of volume.
	VolumeTypes map[string]target.VolumeType
	// LookupVariable returns the value of a variable of the compose document. It returns
	// false for one that is read only when the installer starts.
	LookupVariable func(variable string) (string, bool)
}

// BundleResources is what a bundle that nemo built deploys for its stack.
type BundleResources struct {
	ServiceNames []string
	// Services are how many containers each service has to have.
	Services map[string]ServiceReplicas
	// NetworkKeys and VolumeKeys are what the bundle calls its networks and its
	// volumes. The manifest changes them by these keys.
	NetworkKeys []string
	VolumeKeys  []string
	// Networks and Volumes are those of the stack that the bundle uses.
	Networks []target.Network
	Volumes  []target.Volume
	// UnnamedNetworks and UnnamedVolumes are those that the bundle declares without
	// a name. No other installation may declare them so.
	UnnamedNetworks []string
	UnnamedVolumes  []string
	// HandedOverNetworks and HandedOverVolumes are the names of those that the manifest
	// says are external: nemo may have created them before, and must not remove them.
	HandedOverNetworks []string
	HandedOverVolumes  []string
	// UnresolvedVariables are the variables that the declaration of a network or of a
	// volume of the stack uses, and whose value is not known.
	UnresolvedVariables []string
	InstallerSettings   contract.InstallerSettings
}

// ServiceReplicas is how many containers a service has to have.
type ServiceReplicas struct {
	Replicas int
	// IsMinimum is true if the service is on every node, or if the number is not
	// known: it has at least one container.
	IsMinimum bool
}

// RenderedBundle is a bundle with what it deploys.
type RenderedBundle struct {
	Bundle
	BundleResources
}
