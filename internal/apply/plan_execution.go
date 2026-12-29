package apply

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/sntns/nemo/internal/graph"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/sanitize"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

// planExecution is a plan while it is applied. Its nodes run in parallel.
type planExecution struct {
	Applier
	plan             *plan.Plan
	manifestBundles  load.ManifestBundles
	installedBundles load.InstalledBundles

	// nodeResults are by node ID. Only onNodeEnded writes them, one node at a time.
	nodeResults map[string]plan.NodeResult

	mu sync.Mutex
	// unchangedNodes are the nodes that changed nothing, by node ID.
	unchangedNodes map[string]bool

	removeRunObjectsOnce sync.Once
}

// installerError is an installer that did not succeed.
type installerError struct {
	installationName string
	run              records.Run
	// reason is why it failed, if the installer printed it.
	reason string
}

func (e installerError) Error() string {
	return fmt.Sprintf("%s: %s %s: %s", e.installationName, e.run.Action, e.run.Status, e.run.Message)
}

// runNode does what a node of the plan says, once a slot is free. An image is loaded without
// a slot, because the installers keep theirs while their services start.
func (e *planExecution) runNode(ctx context.Context, nodeID string) error {
	node, _ := e.plan.Node(nodeID)
	if node.Action != plan.ActionLoad {
		releaseSlot, err := e.Runner.AcquireSlot(ctx)
		if err != nil {
			return err
		}
		defer releaseSlot()
	}

	e.Events.Emit(event.Event{
		Kind:   event.Step,
		NodeID: nodeID,
		Action: event.Action(node.Action),
		Status: event.Working,
	})

	isUnchanged := false
	var err error
	switch {
	case node.Kind == plan.KindInstallation && node.Action == plan.ActionInstall:
		isUnchanged, err = e.installBundle(ctx, node)
	case node.Kind == plan.KindInstallation && node.Action == plan.ActionUpgrade:
		isUnchanged, err = e.upgradeBundle(ctx, node)
	case node.Kind == plan.KindInstallation && node.Action == plan.ActionUninstall:
		isUnchanged, err = e.uninstallBundle(ctx, node)
	case node.Kind == plan.KindNetwork && node.Action == plan.ActionCreate:
		err = e.createNetwork(ctx, node)
	case node.Kind == plan.KindNetwork && node.Action == plan.ActionRecreate:
		err = e.recreateNetwork(ctx, node)
	case node.Kind == plan.KindNetwork && node.Action == plan.ActionRemove:
		err = e.removeNetwork(ctx, node)
	case node.Kind == plan.KindVolume && node.Action == plan.ActionCreate:
		err = e.createVolume(ctx, node)
	case node.Kind == plan.KindVolume && node.Action == plan.ActionRemove:
		err = e.removeVolume(ctx, node)
	case node.Kind == plan.KindImage && node.Action == plan.ActionLoad:
		isUnchanged, err = e.loadImage(ctx, node)
	case node.Kind == plan.KindImage && node.Action == plan.ActionRemove:
		isUnchanged, err = e.removeImage(ctx, node)
	case node.Kind == plan.KindInstallation, node.Kind == plan.KindNetwork, node.Kind == plan.KindVolume, node.Kind == plan.KindImage:
		err = errdefs.Errorf(errdefs.ErrNotImplemented, "%s: this version of nemo cannot %s a %s", node.ID, node.Action, node.Kind)
	default:
		err = errdefs.Errorf(errdefs.ErrNotImplemented, "%s: this version of nemo does not know the kind %s", node.ID, node.Kind)
	}
	if err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.unchangedNodes[nodeID] = isUnchanged
	return nil
}

// onNodeEnded keeps the result of a node, and emits the end of its step.
func (e *planExecution) onNodeEnded(nodeID string, result graph.Result) {
	node, _ := e.plan.Node(nodeID)
	nodeResult := plan.NodeResult{
		ID:        nodeID,
		BlockedBy: result.BlockedBy,
		Err:       result.Err,
	}
	eventText := ""

	switch result.State {
	case graph.Done:
		nodeResult.Status = event.Done
		e.mu.Lock()
		isUnchanged := e.unchangedNodes[nodeID]
		e.mu.Unlock()
		if isUnchanged {
			nodeResult.Status = event.Unchanged
		}
		if isUnchanged && node.Action == plan.ActionLoad {
			eventText = "already on the target"
		}
		if isUnchanged && node.Kind == plan.KindImage && node.Action == plan.ActionRemove {
			eventText = "still in use"
		}
	case graph.Failed:
		nodeResult.Status = event.Failed
		// The error may quote what a target or an installer wrote.
		nodeResult.Error = sanitize.Text(result.Err.Error())
		// The event says its node already.
		eventText = strings.TrimPrefix(nodeResult.Error, node.Name+": ")
		var failedInstaller installerError
		if errors.As(result.Err, &failedInstaller) {
			eventText = failedInstaller.run.Message
			nodeResult.Reason = failedInstaller.reason
		}
	case graph.NotRun:
		nodeResult.Status = event.NotRun
		blockingNode, _ := e.plan.Node(result.BlockedBy)
		nodeResult.Error = e.plan.NodeTitle(blockingNode) + " failed"
		eventText = nodeResult.Error
	case graph.Canceled:
		nodeResult.Status = event.Canceled
	}

	e.nodeResults[nodeID] = nodeResult
	e.Events.Emit(event.Event{
		Kind:   event.Step,
		NodeID: nodeID,
		Action: event.Action(node.Action),
		Status: nodeResult.Status,
		Text:   eventText,
		Reason: nodeResult.Reason,
	})
}
