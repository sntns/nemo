package enginetest

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
)

// CheckStream checks that the events of a command follow the rules of pkg/event: the step
// of the command contains all the others, each step ends once and before the step that
// contains it, and no event is about a node that has ended.
func CheckStream(events []event.Event) error {
	var stackNames []string
	for _, checkedEvent := range events {
		if !slices.Contains(stackNames, checkedEvent.Stack) {
			stackNames = append(stackNames, checkedEvent.Stack)
		}
	}

	var streamErrors []error
	for _, stackName := range stackNames {
		var stackEvents []event.Event
		for _, checkedEvent := range events {
			if checkedEvent.Stack == stackName {
				stackEvents = append(stackEvents, checkedEvent)
			}
		}
		streamErrors = append(streamErrors, checkStackStream(stackName, stackEvents)...)
	}
	return errors.Join(streamErrors...)
}

// stepKey identifies a step. The step of the command has no node and no resource.
type stepKey struct {
	nodeID   string
	resource string
	action   event.Action
}

func checkStackStream(stackName string, events []event.Event) []error {
	var streamErrors []error
	openSteps := map[stepKey]bool{}
	isCommandEnded := false
	endedNodes := map[string]bool{}
	var previousTime time.Time

	for i, checkedEvent := range events {
		addError := func(reason string) {
			streamErrors = append(streamErrors, fmt.Errorf("event %d of %q, %s: %+v", i, stackName, reason, checkedEvent))
		}
		isOfCommand := checkedEvent.NodeID == "" && checkedEvent.Resource == ""
		if checkedEvent.Time.IsZero() || checkedEvent.Operation == "" {
			addError("no time or no operation")
		}
		if checkedEvent.Time.Before(previousTime) {
			addError("earlier than the previous event")
		}
		if i == 0 && (!isOfCommand || checkedEvent.Status != event.Working) {
			addError("the command has not started")
		}
		if isCommandEnded || endedNodes[checkedEvent.NodeID] && checkedEvent.Kind != event.Warning {
			addError("the command or the node has already ended")
		}
		previousTime = checkedEvent.Time

		if checkedEvent.Kind != event.Step || checkedEvent.Action == "" {
			continue
		}
		step := stepKey{
			nodeID:   checkedEvent.NodeID,
			resource: checkedEvent.Resource,
			action:   checkedEvent.Action,
		}
		if !checkedEvent.Status.IsEnded() {
			openSteps[step] = true
			continue
		}
		// A node that did not run, or that was canceled, may end without a start.
		if !openSteps[step] && checkedEvent.Status != event.NotRun && checkedEvent.Status != event.Canceled {
			addError("an end without a start")
		}
		delete(openSteps, step)
		if checkedEvent.Resource != "" {
			continue
		}

		// The command or the node ends: no step inside it is left open.
		for openStep := range openSteps {
			if isOfCommand || openStep.nodeID == checkedEvent.NodeID {
				addError(fmt.Sprintf("ended before the step %s %s %s", openStep.nodeID, openStep.resource, openStep.action))
			}
		}
		if isOfCommand {
			isCommandEnded = true
		} else {
			endedNodes[checkedEvent.NodeID] = true
		}
	}
	if !isCommandEnded {
		streamErrors = append(streamErrors, fmt.Errorf("the command on %q never ended", stackName))
	}
	return streamErrors
}
