package planner

import (
	"fmt"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/status"
	"github.com/sntns/nemo/pkg/target"
)

// Input is everything that a plan is made from.
type Input struct {
	Stack string
	// ManifestName names the manifest in messages: shop.yaml.
	ManifestName string
	plan.Request
	// Desired are the installations of the manifest, in its order. A down has none.
	Desired []DesiredInstallation
	// ManifestDependencies are, by installation, the installations that the manifest
	// names as its dependencies. ExternalInstallations are the external ones. A down has
	// them too.
	ManifestDependencies  map[string][]string
	ExternalInstallations []string
	// Records have the end of every run that ended. For a stack without records, the engine
	// gives empty ones, whose serial is 0. The planner takes nil for the same.
	Records *records.StackRecords
	Target  records.TargetID
	// Address is how this command reaches Target. It is empty if it is not known.
	Address          target.Address
	InstallerSupport InstallerSupport
	// Uninstalls is what each uninstall of the plan needs, by installation.
	Uninstalls map[string]UninstallInput
	// Statuses are the answers to io.cnab.status, by installation. Only an up under
	// PolicyOnChange has them.
	Statuses map[string]status.Result
	// RunningInstallers are the installers that run on the target, whoever started
	// them.
	RunningInstallers []RunningInstaller
	// Networks are those that the bundles declare, then the others of the stack.
	Networks []Network
	// Volumes are those that the bundles declare.
	Volumes []Volume
	// InstallationsWithServices are the installations that have services on the
	// target, when the records say that none is installed.
	InstallationsWithServices []string
	// ServicesWithoutInstallation are the services of the stack that belong to no
	// installation: nemo 0.21 or earlier installed them.
	ServicesWithoutInstallation []string
	// RemovableVolumes are the volumes of the stack, and Images the images of its
	// installations, for a down that removes them.
	RemovableVolumes []target.VolumeSummary
	Images           map[string][]string
	// Problems are what is already known to be wrong. The plan is refused with them,
	// and with everything that it finds wrong itself.
	Problems errdefs.Diagnostics
	// LoadErrorsByMissingImage has each image that the target does not have, with the
	// reason why nemo cannot load it, or nil if it can.
	LoadErrorsByMissingImage map[string]error
	// Notes are what an apply of the plan records in addition to its nodes.
	Notes    errdefs.Diagnostics
	Warnings errdefs.Diagnostics
}

// DesiredInstallation is an installation of the manifest, with its inputs for the
// action that SelectUpAction returns.
type DesiredInstallation struct {
	Name     string
	External bool
	// Ignored is true if the plan does not act on it: the command does not name it,
	// or Problems say what is wrong with it.
	Ignored          bool
	Bundle           plan.BundleRef
	Images           map[string]string
	IsBuiltByNemo    bool
	IsDockerRequired bool
	// LeavesNothingOnTarget is true if the bundle creates nothing on the target: all the
	// targets of the stack share this installation.
	LeavesNothingOnTarget bool
	// Parameters and Credentials are compared with those of the last run.
	// ParametersApplyTo and CredentialsApplyTo are the actions that take each one:
	// every action if there is none.
	Parameters         map[string]records.InputValue
	ParametersApplyTo  map[string][]string
	Credentials        map[string]records.InputValue
	CredentialsApplyTo map[string][]string
	// OutputSources maps a parameter to the output of its own bundle that is its value.
	OutputSources map[string]string
	// DependencySources maps a parameter to the installation whose output is its value.
	DependencySources map[string]string
	// UnknownParameters are the parameters whose value is an output that is not
	// recorded yet, or whose recorded value is not valid. InvalidOutputs says why the
	// recorded value of a parameter is not valid.
	UnknownParameters []string
	InvalidOutputs    map[string]string
	// Dependencies are the installations that give what its bundle requires, by alias.
	Dependencies map[string]string
	// ObjectIDs are the networks and the volumes of the stack that its services use,
	// by the ID of their node. Each has the ID that the target gives it, or none if
	// the plan creates it.
	ObjectIDs    map[string]string
	ServiceNames []string
	// UnnamedNetworks and UnnamedVolumes are those that its bundle declares without a
	// name.
	UnnamedNetworks []string
	UnnamedVolumes  []string
	// MissingCredentials are the required credentials that nothing gives.
	MissingCredentials []string
	// ProjectErrors are why gill would refuse to deploy it. They matter only if the plan
	// installs or changes it: see checkProjects.
	ProjectErrors []string
	// SecretNames are the names of the secrets that it is given, for any action.
	SecretNames plan.InputNames
	// MissingImages are the images that nemo loads for it and that the target does not
	// have.
	MissingImages []string
}

// UninstallInput is what the uninstall of an installation needs.
type UninstallInput struct {
	// MissingInputs are the inputs that it needs and that nothing gives.
	MissingInputs plan.InputNames
	// ParametersDigest is the digest of the inputs that it is given.
	ParametersDigest string
	ServiceNames     []string
	// OutputSources maps a parameter to the output of its own bundle that is its value.
	OutputSources map[string]string
	// DependencySources, UnknownParameters and InvalidOutputs are as in
	// DesiredInstallation.
	DependencySources map[string]string
	UnknownParameters []string
	InvalidOutputs    map[string]string
	// MissingImages has the image of its installer, if the target does not have it any
	// more.
	MissingImages []string
}

// RunningInstaller is an installer that runs on the target.
type RunningInstaller struct {
	Installation string
	ID           string
	Name         string
	Action       string
	StartedAt    string
	StopCommand  string
}

// Describe returns why nothing else may act on the installation.
func (r RunningInstaller) Describe() string {
	return fmt.Sprintf("the installer is still running (%s, run %s, %s since %s): wait until it ends, or stop it with: %s", r.Name, r.ID, r.Action, r.StartedAt, r.StopCommand)
}
