// Package orchestrator defines how nemo works on the target of a stack. An
// orchestrator identifies the target and says how an installer reaches it. It may
// also manage the networks, the volumes and the images that the installations of the
// stack share, and show their services: these are the optional interfaces. It does
// not deploy the services of an installation: the installer of the bundle does. For
// the bundles that nemo built, that is gill, in pkg/installer.
//
// Every orchestrator implements Orchestrator. The other interfaces are
// optional: AddressReader, NetworkManager, VolumeManager, ServiceReader,
// ImageRemover and ImageLoader. nemo finds them with a type assertion, as database/sql does for
// a driver. A new feature is a new optional interface, so that an orchestrator
// written outside nemo still compiles.
package orchestrator

import (
	"context"
	"io"

	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// Orchestrator works on the target of one stack, the one of its plugin.Config. It
// connects at the first call that takes a context.
type Orchestrator interface {
	// Capabilities returns what the target has. nemo calls it before it connects.
	Capabilities() target.Capabilities
	// GetIdentity returns an ID of the target that never changes, such as the
	// ID of a Swarm cluster or of a Docker engine. The records have this ID, so
	// that nemo never takes one target for another.
	GetIdentity(ctx context.Context) (target.Identity, error)
	// GetAccess returns what an installer needs to reach the target. nemo gives
	// it to gill, and to a bundle that requires io.cnab.docker.
	GetAccess(ctx context.Context) (target.Access, error)
	// Close closes the connection. The services keep running.
	Close() error
}

// AddressReader is implemented by an orchestrator that says where its target is. nemo
// shows this address when the manifest gives another one and the stack is still there.
type AddressReader interface {
	// ReadAddress returns the address that this orchestrator connects to. It does not
	// connect.
	ReadAddress() (target.Address, error)
}

// NetworkManager is implemented by an orchestrator that manages the networks
// that the installations of a stack share. The bundles that nemo built need it,
// because their services are on the network of the stack. A network of the
// stack has the label of the stack and no label of an installation. A network
// that an installer creates has both.
type NetworkManager interface {
	// InspectNetworks looks up each network by its name. It returns one
	// inspection for each network, in the same order.
	InspectNetworks(ctx context.Context, networks []target.Network) ([]target.NetworkInspection, error)
	// ListNetworks returns the networks that have the label of the stack, whether
	// nemo or an installer created them.
	ListNetworks(ctx context.Context) ([]target.NetworkSummary, error)
	// CreateNetwork creates a network of the stack. The error is
	// errdefs.ErrAlreadyExists if any network has the name.
	CreateNetwork(ctx context.Context, network target.Network) error
	// RecreateNetwork changes a network of the stack to its new declaration. If
	// the target cannot change a network in place, it takes the services of the
	// stack off the network, removes it, creates it again and puts the services
	// back. If a step fails, it puts the former network and its services back. If
	// the network does not exist, it creates it.
	//
	// It changes nothing in two cases: the error is errdefs.ErrPrecondition if the
	// network does not belong to the stack, and errdefs.ErrConflict if something
	// outside the stack uses it.
	//
	// nemo gives it a context that does not end when the command is interrupted:
	// services would otherwise be left without their network.
	RecreateNetwork(ctx context.Context, network target.Network) error
	// RemoveNetwork removes a network of the stack. It does nothing if the
	// network does not exist. The error is errdefs.ErrPrecondition if the
	// network does not belong to the stack, and errdefs.ErrConflict if it is in
	// use.
	RemoveNetwork(ctx context.Context, networkName string) error
}

// VolumeManager is implemented by an orchestrator that manages the volumes that
// the installations of a stack share. The bundles that nemo built need it. It
// has no RecreateVolume, which would lose the data.
type VolumeManager interface {
	// InspectVolumes looks up each volume by its name. It returns one
	// inspection for each volume, in the same order.
	InspectVolumes(ctx context.Context, volumes []target.Volume) ([]target.VolumeInspection, error)
	// ListVolumes returns the volumes that have the label of the stack, on every
	// node, whether nemo or an installer created them.
	ListVolumes(ctx context.Context) ([]target.VolumeSummary, error)
	// CreateVolume creates a volume of the stack. The error is
	// errdefs.ErrAlreadyExists if any volume has the name.
	CreateVolume(ctx context.Context, volume target.Volume) error
	// RemoveVolume removes a volume of the stack from every node. It does
	// nothing if the volume does not exist. The error is
	// errdefs.ErrPrecondition if the volume does not belong to the stack, and
	// errdefs.ErrConflict if it is in use.
	RemoveVolume(ctx context.Context, volumeName string) error
}

// ServiceReader is implemented by an orchestrator that shows the services of a
// stack. It finds them by the label of the stack, not in the records.
type ServiceReader interface {
	// ListServices returns the services of the stack.
	ListServices(ctx context.Context) ([]Service, error)
	// GetServiceLogs reads the logs of all the containers of a service. Two
	// installations of the stack may each have a service of this name: it reads the
	// logs of both, unless the options name one. The error is errdefs.ErrNotFound if
	// there is no such service.
	GetServiceLogs(ctx context.Context, serviceName string, options LogOptions) (io.ReadCloser, error)
}

// ImageRemover is implemented by an orchestrator that removes images, for nemo
// down --rmi all.
type ImageRemover interface {
	// RemoveImage removes an image from every node. It does nothing if the
	// image does not exist. The error is errdefs.ErrConflict if the image is in
	// use.
	RemoveImage(ctx context.Context, imageName string) error
}

// ImageLoader is implemented by an orchestrator that receives images from nemo,
// without a registry. A manifest asks for it with target.images: load.
type ImageLoader interface {
	// GetMachine describes the machine that LoadImage loads on.
	GetMachine(ctx context.Context) (target.Machine, error)
	// FindImages returns the images that the machine has among imageNames, which
	// are all written name@digest, whether nemo loaded them or the machine pulled
	// them. The value for an image is the name by which the machine runs it:
	// name@digest if the machine knows that name, or an image ID. Both always mean
	// the same content. The map does not have an image that the machine does not
	// have, or that it has for another platform only.
	FindImages(ctx context.Context, imageNames []string) (runNamesByImageName map[string]string, err error)
	// LoadImage loads an image into the machine. FindImages then finds
	// it. It calls reportSentBytes with the number of bytes sent so far, as it
	// sends them. If it is interrupted, FindImages does not find the
	// image.
	LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error
}

// Service is what nemo status shows of a service of a stack.
type Service struct {
	Installation string `json:"installation"`
	Name         string `json:"name"`
	// State is the state in the words of the target. It is shown as it is.
	State string `json:"state"`
	// Running is the number of containers that are up. A container with a health
	// check counts once it is healthy, and that of a job once it has succeeded.
	// Desired is the number of containers that the service must have.
	Running int `json:"running"`
	Desired int `json:"desired"`
}

// IsReady reports whether all the containers that the service must have are up.
func (service Service) IsReady() bool { return service.Running >= service.Desired }

// LogOptions selects the lines that GetServiceLogs reads.
type LogOptions struct {
	// Installation keeps only the services of one installation. Empty means all.
	Installation string
	// Follow also reads the new lines, until the context ends.
	Follow bool
	// Tail is the number of last lines to start with, or "all". Empty means all.
	Tail string
}

// Factories has the orchestrators that nemo knows, by name.
type Factories = plugin.Factories[Orchestrator]
