// Package plan has the plan of an up or of a down: what the command will do, in
// which order and why. A dry run prints it. Terraform saves it, and the apply
// checks that it is still what must be done. A plan never has the value of a
// secret.
package plan

import (
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/status"
	"github.com/sntns/nemo/pkg/target"
)

// SchemaVersion is the version of the plans that this nemo writes. It refuses to
// apply a plan of another version.
const SchemaVersion = 1

// Direction is the command that a plan is for.
type Direction string

const (
	DirectionUp   Direction = "up"
	DirectionDown Direction = "down"
)

// Policy tells when an up upgrades an installation that is already installed.
type Policy string

const (
	// PolicyConverge upgrades it at every up, so that its bundle repairs what
	// somebody changed by hand on the target. The CLI uses it.
	PolicyConverge Policy = "converge"
	// PolicyOnChange upgrades it if its bundle, an input or the target changed, if
	// its last run failed, or if its status action reports a problem. The
	// Terraform provider uses it.
	PolicyOnChange Policy = "on-change"
)

// Action is what a node does.
type Action string

const (
	ActionInstall   Action = "install"
	ActionUpgrade   Action = "upgrade"
	ActionUninstall Action = "uninstall"
	ActionCreate    Action = "create"
	ActionRecreate  Action = "recreate"
	ActionRemove    Action = "remove"
	// ActionLoad copies an image to a target that does not have it.
	ActionLoad Action = "load"
)

// Kind is the kind of object that a node acts on.
type Kind string

const (
	KindInstallation Kind = "installation"
	KindNetwork      Kind = "network"
	KindVolume       Kind = "volume"
	KindImage        Kind = "image"
)

// Request has the options of the up or of the down. They are in the plan, so an
// apply only needs the plan.
type Request struct {
	Direction Direction `json:"direction"`
	Policy    Policy    `json:"policy"`
	// Installations has the names that the user gave to the command. If it is
	// empty, the command is for the whole stack.
	Installations []string `json:"installations,omitempty"`
	// ForceRecreate has the installations to upgrade even if nothing changed.
	// Their services are restarted.
	ForceRecreate []string `json:"forceRecreate,omitempty"`
	// RemoveVolumes removes the volumes of the stack, with their data. It is only
	// for a down, as RemoveImages.
	RemoveVolumes bool `json:"removeVolumes,omitempty"`
	// RemoveImages removes the images of the bundles, except those that a
	// container uses.
	RemoveImages bool `json:"removeImages,omitempty"`
	// CreateOnly makes the up fail if the stack is already installed.
	CreateOnly bool `json:"createOnly,omitempty"`
	// PreviousTargets are the targets that the caller left, the last one first. For
	// example, the host of a Terraform resource changed. What is there stays, and so do its
	// records. But it is no reason to keep an installation that is on no target, such as a
	// bucket: nobody else uses it.
	PreviousTargets []string `json:"previousTargets,omitempty"`
}

// Plan is the plan of an up or of a down of a stack.
type Plan struct {
	SchemaVersion int    `json:"schemaVersion"`
	Stack         string `json:"stack"`
	Request
	// Serial is the serial of the records that the plan was made from, or 0 if
	// there were no records. The apply fails if the records have another serial.
	Serial int64 `json:"serial"`
	// Target is the target that the plan was made for. The apply fails on another
	// target.
	Target string `json:"target"`
	// Nodes has the actions of the plan. Each node comes after those that it
	// depends on.
	Nodes []Node `json:"nodes"`
	// Versions has the version that each installation will have after the apply,
	// by the name of the installation. It does not depend on the success of the
	// apply.
	Versions map[string]string   `json:"versions,omitempty"`
	Warnings errdefs.Diagnostics `json:"warnings,omitempty"`
	// Notes has what the apply only changes in the records, so no node has it.
	// For example, a run ended while nemo was not running.
	Notes errdefs.Diagnostics `json:"notes,omitempty"`
	// Statuses has the result of the status action (io.cnab.status) of the
	// installations, by name. The apply uses these results, and does not run the
	// action again.
	Statuses map[string]status.Result `json:"statuses,omitempty"`
	// Pins has the bundle and the parameters that the plan was made with, by the
	// name of the installation. The apply runs these bundles, even if their tag has
	// moved to another bundle.
	Pins map[string]Pin `json:"pins,omitempty"`
}

// Node is one action of the plan on one object.
type Node struct {
	ID     string  `json:"id"`
	Kind   Kind    `json:"kind"`
	Name   string  `json:"name"`
	Action Action  `json:"action"`
	Causes []Cause `json:"causes,omitempty"`
	// DependsOn has the IDs of the nodes that must succeed before this one starts.
	DependsOn []string   `json:"dependsOn,omitempty"`
	Bundle    *BundleRef `json:"bundle,omitempty"`
	// ParametersDigest is the digest of the parameters, as in Pin.
	ParametersDigest string `json:"parametersDigest,omitempty"`
	// UnknownParameters has the parameters whose value is an output of another
	// node. It is only known during the apply.
	UnknownParameters []string `json:"unknownParameters,omitempty"`
	// ForceRecreate restarts the services of the installation even if nothing
	// changed.
	ForceRecreate bool `json:"forceRecreate,omitempty"`
	// Object describes the network or the volume of a node of this kind.
	Object *Object `json:"object,omitempty"`
}

// NodeResult is the result of a node after an apply.
type NodeResult struct {
	ID     string       `json:"id"`
	Status event.Status `json:"status"`
	Error  string       `json:"error,omitempty"`
	// Reason is the error that the installer printed, if it printed one.
	Reason string `json:"reason,omitempty"`
	// BlockedBy is the ID of the node that failed, if this node did not run
	// because of it.
	BlockedBy string `json:"blockedBy,omitempty"`
	// Err is the error of the field Error, for errors.Is.
	Err error `json:"-"`
}

// BundleRef identifies the bundle that a node runs.
type BundleRef struct {
	Address    string `json:"address"`
	Repository string `json:"repository,omitempty"`
	Version    string `json:"version,omitempty"`
	Digest     string `json:"digest,omitempty"`
}

// Pin has the bundle and the parameters that an installation was planned with.
type Pin struct {
	BundleDigest string `json:"bundleDigest"`
	// ParametersDigest is the digest of the names and the values of the
	// parameters. For a secret, it has the version instead of the value. For a
	// parameter that comes from another installation, it only has the name.
	ParametersDigest string `json:"parametersDigest"`
	// SecretNames has the names of the inputs that are secrets, for all the actions
	// of the bundle.
	SecretNames InputNames `json:"secretNames,omitzero"`
}

// Object is a network or a volume of the stack, as the bundles declare it.
type Object struct {
	Kind Kind   `json:"kind"`
	Name string `json:"name"`
	// Hash is the hash of the declaration. nemo compares it with that of the object
	// on the target.
	Hash       string            `json:"hash"`
	Driver     string            `json:"driver,omitempty"`
	Internal   bool              `json:"internal,omitempty"`
	Attachable bool              `json:"attachable,omitempty"`
	EnableIPv4 *bool             `json:"enableIPv4,omitempty"`
	EnableIPv6 *bool             `json:"enableIPv6,omitempty"`
	IPAM       target.IPAM       `json:"ipam,omitzero"`
	Options    map[string]string `json:"options,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	// DeclaredBy has the installations whose bundle declares the object.
	DeclaredBy []string `json:"declaredBy,omitempty"`
}

// InputNames has the names of some inputs. Credentials and parameters are apart,
// because CNAB allows a credential and a parameter of the same name.
type InputNames struct {
	Credentials []string `json:"credentials,omitempty"`
	Parameters  []string `json:"parameters,omitempty"`
}

// Node returns the node that has this ID, and whether the plan has it.
func (p *Plan) Node(nodeID string) (Node, bool) {
	for _, node := range p.Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return Node{}, false
}

// BundleDigests returns the digest of each bundle that the plan was made with, by
// the name of the installation.
func (p *Plan) BundleDigests() map[string]string {
	bundleDigests := map[string]string{}
	for installationName, pin := range p.Pins {
		bundleDigests[installationName] = pin.BundleDigest
	}
	return bundleDigests
}
