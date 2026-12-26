package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/status"
)

// errTimeout is the cause of the context of an action that lasted too long.
var errTimeout = errors.New("timed out")

// RunOperation performs an action, and reports whether it changed something on
// the target. It never emits two events at the same time.
func RunOperation(ctx context.Context, operation Operation, factories Factories, events event.Sink) (hasChanged bool, err error) {
	parameters, err := operation.readNemoParameters()
	if err != nil {
		return false, err
	}
	if parameters.orchestratorName == "" {
		return false, fmt.Errorf("parameter %s is required: it gives the orchestrator of the target", contract.ParameterOrchestrator)
	}

	project, err := operation.newProject(ctx, parameters)
	if err != nil {
		if operation.Action != cnab.ActionUninstall {
			return false, err
		}
		// An uninstall finds what it removes by the labels, so it does not need
		// the project. Without this, a bundle that cannot be loaded could never
		// be uninstalled.
		events.Emit(event.Event{
			Kind: event.Warning,
			Text: fmt.Sprintf("the compose document cannot be loaded, so the services are removed in no particular order: %v", err),
		})
		project = &Project{
			Installation: operation.Installation,
			Compose:      &types.Project{Name: operation.Installation.Stack},
		}
	}

	ctx, cancel := context.WithTimeoutCause(ctx, parameters.timeout, errTimeout)
	defer cancel()

	recorder := &changeRecorder{events: events}
	deployer, err := factories.Open(ctx, parameters.orchestratorName, Config{Events: recorder})
	if err != nil {
		return false, err
	}
	defer func() { _ = deployer.Close() }() //nolint:errcheck // the action is over

	err = operation.runAction(ctx, deployer, project)
	if err != nil && errors.Is(context.Cause(ctx), errTimeout) {
		err = fmt.Errorf("%w (timeout %s, set by parameter %s)", err, parameters.timeout, contract.ParameterTimeout)
	}
	return recorder.hasChanged, err
}

func (operation Operation) runAction(ctx context.Context, deployer Deployer, project *Project) error {
	switch operation.Action {
	case cnab.ActionInstall, cnab.ActionUpgrade:
		if err := deployer.Validate(project); err != nil {
			return err
		}
		if err := deployer.Install(ctx, project); err != nil {
			return err
		}
		return operation.writeOutputs()

	case cnab.ActionUninstall:
		return deployer.Uninstall(ctx, project)

	case cnab.ActionValidate:
		return deployer.Validate(project)

	case status.Action:
		report, err := deployer.Status(ctx, project)
		if err != nil {
			return err
		}
		reportContent, err := json.Marshal(report)
		if err != nil {
			return err
		}
		reportPath := cnab.OutputsDirectory + "/" + status.Output
		statusOutput, ok := operation.Bundle.Outputs[status.Output]
		if ok {
			reportPath = statusOutput.Path
		}
		return operation.container.WriteFile(reportPath, reportContent)
	}
	return errdefs.Errorf(errdefs.ErrUnsupported, "unknown action %s: this bundle has the actions install, upgrade, uninstall, validate and %s", operation.Action, status.Action)
}

// changeRecorder forwards the events, and records whether one of them says that
// something changed. A Deployer waits for several services at the same time, so the
// mutex keeps their events one after the other.
type changeRecorder struct {
	mutex      sync.Mutex
	events     event.Sink
	hasChanged bool
}

func (r *changeRecorder) Emit(e event.Event) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if e.Kind == event.Step && e.Status == event.Done {
		r.hasChanged = true
	}
	r.events.Emit(e)
}
