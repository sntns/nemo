// Package apply runs a plan, node by node, and records what each run did. It
// writes the records only with the recorder, and changes the target only with the
// driver and the orchestrator.
package apply

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/sntns/nemo/internal/bus"
	"github.com/sntns/nemo/internal/graph"
	"github.com/sntns/nemo/internal/images"
	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/operation"
	"github.com/sntns/nemo/internal/runner"
	"github.com/sntns/nemo/internal/store"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// maxParallelLoads is how many images are sent to the target at once.
const maxParallelLoads = 10

// Applier applies the plans of a stack on one target.
type Applier struct {
	TargetID records.TargetID
	// Address is recorded with the target. It is empty if it is not known.
	Address target.Address
	// IsDockerTarget is true if the target is a Docker. A bundle that does not use
	// this Docker leaves nothing on the target.
	IsDockerTarget bool
	// NetworkManager, VolumeManager and ImageRemover are nil if the target does not
	// have them. No plan uses them then.
	NetworkManager orchestrator.NetworkManager
	VolumeManager  orchestrator.VolumeManager
	ImageRemover   orchestrator.ImageRemover
	ImageLoader    images.Loader
	Recorder       *store.Recorder
	Runner         runner.Runner
	// Events receives the events of the nodes.
	Events           *bus.Bus
	InputResolver    inputs.Resolver
	OperationBuilder operation.Builder
	// User is who runs the command, for the records.
	User string
	Now  func() time.Time
}

// Result is how the nodes of a plan ended.
type Result struct {
	// Nodes are in the order of the plan.
	Nodes []plan.NodeResult
	// Status is the status of the whole command.
	Status records.RunStatus
	// Serial is the serial of the records at the end.
	Serial int64
}

// Apply runs a plan with the bundles that it was made from. If it returns no Result,
// nothing ran.
func (a Applier) Apply(ctx context.Context, appliedPlan *plan.Plan, manifestBundles load.ManifestBundles, installedBundles load.InstalledBundles) (*Result, error) {
	// Record that the command runs
	lastOperation := records.Operation{
		Name:   string(appliedPlan.Direction),
		Status: records.Running,
		User:   a.User,
		Time:   a.Now(),
	}
	err := a.Recorder.Update(ctx, func(stackRecords *records.StackRecords) {
		stackRecords.LastOperation = lastOperation
		if !a.TargetID.IsZero() && !a.Address.IsZero() {
			if stackRecords.Addresses == nil {
				stackRecords.Addresses = map[string]target.Address{}
			}
			stackRecords.Addresses[a.TargetID.String()] = a.Address
		}
		// Record the new address of a bundle that was copied to another registry: its digest
		// is the same, and the former address may not have it any more. An installation that
		// has a node is recorded with its bundle when it runs.
		for installationName, bundle := range manifestBundles.Bundles {
			_, hasNode := appliedPlan.Node(plan.NodeID(plan.KindInstallation, installationName))
			recordedInstallation := stackRecords.Installations[installationName]
			if !hasNode && recordedInstallation != nil && recordedInstallation.Bundle.Digest == bundle.Digest {
				recordedInstallation.RelocateBundle(bundle.ToRecord())
			}
		}
	})
	if err != nil {
		return nil, err
	}

	// Run the nodes
	execution := &planExecution{
		Applier:          a,
		plan:             appliedPlan,
		manifestBundles:  manifestBundles,
		installedBundles: installedBundles,
		nodeResults:      map[string]plan.NodeResult{},
		unchangedNodes:   map[string]bool{},
	}
	graphNodes := []graph.Node{}
	for _, node := range appliedPlan.Nodes {
		graphNode := graph.Node{
			ID:        node.ID,
			DependsOn: node.DependsOn,
		}
		if node.Action == plan.ActionLoad {
			graphNode.Group = string(node.Action)
		}
		graphNodes = append(graphNodes, graphNode)
	}
	maxRunningByGroup := map[string]int{string(plan.ActionLoad): maxParallelLoads}
	_, err = graph.Walk(ctx, graphNodes, maxRunningByGroup, execution.onNodeEnded, execution.runNode)
	if err != nil {
		// The nodes cannot be put in order, as in a cycle: none ran. A node that fails is not
		// an error here, but in its result.
		recordError := a.Recorder.Update(context.WithoutCancel(ctx), func(stackRecords *records.StackRecords) {
			lastOperation.Status = records.Failed
			lastOperation.Time = a.Now()
			stackRecords.LastOperation = lastOperation
		})
		return nil, errors.Join(err, recordError)
	}
	result := &Result{
		Nodes:  []plan.NodeResult{},
		Status: records.Succeeded,
	}
	for _, node := range appliedPlan.Nodes {
		nodeResult := execution.nodeResults[node.ID]
		result.Nodes = append(result.Nodes, nodeResult)
		if nodeResult.Status != event.Done && nodeResult.Status != event.Unchanged {
			result.Status = records.Failed
		}
	}

	// Record how the command ended, even if it was canceled
	err = a.Recorder.Update(context.WithoutCancel(ctx), func(stackRecords *records.StackRecords) {
		// An installation that was never installed, and that nothing asks for any more, is
		// removed from the records. Any other is the only trace of what is on a target.
		for installationName, recordedInstallation := range stackRecords.Installations {
			isWholeStack := len(appliedPlan.Installations) == 0
			isNamedByDown := appliedPlan.Direction == plan.DirectionDown && slices.Contains(appliedPlan.Installations, installationName)
			_, isInManifest := manifestBundles.Bundles[installationName]
			wasNeverInstalled := recordedInstallation.LastAppliedRun.Action == "" && recordedInstallation.PendingRun == nil
			if (isWholeStack || isNamedByDown) && !isInManifest && wasNeverInstalled {
				delete(stackRecords.Installations, installationName)
			}
		}
		if result.Status == records.Succeeded {
			for _, recordedInstallation := range stackRecords.Installations {
				if !recordedInstallation.IsPresent() {
					// Nothing that it used is left on the target.
					recordedInstallation.Inputs.ObjectIDs = nil
				}
			}
			if appliedPlan.Direction == plan.DirectionUp && len(appliedPlan.Installations) == 0 {
				delete(stackRecords.OtherTargets, appliedPlan.PreviousTarget)
				if appliedPlan.PreviousTarget != a.TargetID.String() {
					delete(stackRecords.Addresses, appliedPlan.PreviousTarget)
				}
			}
		}
		lastOperation.Status = result.Status
		lastOperation.Time = a.Now()
		stackRecords.LastOperation = lastOperation
	})
	execution.removeRecordedRunObjects(ctx)
	if err != nil {
		return result, err
	}
	result.Serial = a.Recorder.StackRecords().Serial
	return result, nil
}
