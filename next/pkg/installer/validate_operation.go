package installer

import (
	"context"

	"github.com/sntns/nemo/next/pkg/plugin"
)

// ProjectValidators has the Validate of each orchestrator that gill knows, by the name of
// the orchestrator.
type ProjectValidators map[string]func(project *Project) error

// ValidateOperation returns an error that lists why RunOperation would refuse the
// operation. nemo calls it before it runs any installer. It does not connect to the
// target, and it has no container: the content of the files that are in the image of the
// installer is not checked.
func ValidateOperation(ctx context.Context, operation Operation, validators ProjectValidators) error {
	parameters, err := operation.readNemoParameters()
	if err != nil {
		return err
	}
	validateProject, err := plugin.Find("orchestrator", validators, parameters.orchestratorName)
	if err != nil {
		return err
	}
	operation.hasNoImage = true
	project, err := operation.newProject(ctx, parameters)
	if err != nil {
		return err
	}
	return validateProject(project)
}
