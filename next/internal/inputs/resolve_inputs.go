package inputs

import (
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/records"
)

// ResolvedInputs is an installation with its inputs for an action. The action can run
// if there is no unknown parameter and no missing credential.
type ResolvedInputs struct {
	load.Installation
	Action           string
	Parameters       map[string]string
	SecretParameters map[string]Secret
	Credentials      map[string]Secret
	// RecordedInputs is what the records keep of the inputs, for the next plan to
	// compare.
	RecordedInputs records.Inputs
	// OutputSources maps a parameter to the output of its own bundle that is its value.
	OutputSources map[string]string
	// DependencySources maps a parameter to the other installation whose output is
	// its value.
	DependencySources map[string]string
	// UnknownParameters are the parameters whose value is an output that is not
	// recorded yet, or whose recorded value is not valid.
	UnknownParameters []string
	// InvalidOutputs says why the recorded value of a parameter is not valid. An unknown
	// parameter that is not here has no recorded value.
	InvalidOutputs map[string]string
	// MissingCredentials are the required credentials that no source gives.
	MissingCredentials []string
}

// ResolveInputs finds the inputs of an installation for an action. Its error is
// errdefs.Diagnostics, with all that is wrong. The inputs that could be resolved are
// returned with it.
func (r Resolver) ResolveInputs(stackRecords *records.StackRecords, installation load.Installation, action string) (ResolvedInputs, error) {
	resolvedInputs := ResolvedInputs{
		Installation:     installation,
		Action:           action,
		Parameters:       map[string]string{},
		SecretParameters: map[string]Secret{},
		Credentials:      map[string]Secret{},
		RecordedInputs: records.Inputs{
			Parameters:  map[string]records.InputValue{},
			Credentials: map[string]records.InputValue{},
		},
		OutputSources:     ListOutputSources(installation.Bundle.Document, installation.ManifestInstallation, action),
		DependencySources: map[string]string{},
		InvalidOutputs:    map[string]string{},
	}

	// These are the inputs of the last install or upgrade.
	var previousInputs records.Inputs
	if stackRecords != nil && stackRecords.Installations[installation.ManifestInstallation.Name] != nil {
		previousInputs = stackRecords.Installations[installation.ManifestInstallation.Name].Inputs
	}

	problems := r.resolveParameters(stackRecords, &resolvedInputs, previousInputs.Parameters)
	problems = append(problems, r.resolveCredentials(&resolvedInputs, previousInputs.Credentials)...)
	return resolvedInputs, problems.Err()
}
