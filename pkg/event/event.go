// Package event defines how nemo reports its progress. A command has one stream
// of events. Every layer writes to it, and only the front end reads it: a
// terminal, --progress json, or the logs of Terraform.
//
// A component receives the Sink when it is created; its methods do not take one.
// They return their results and their errors, which are never sent as events
// instead.
//
// An operation that takes time is a step: it starts, may report its progress,
// and ends. The fields of an event say which step it belongs to. The step of
// the command has no NodeID and no Resource, the step of a node of the plan has
// its NodeID, and a step inside a node also has a Resource. The end of a step
// ends the steps inside it. The events of one node are in order; those of
// different nodes are mixed.
//
// An error is reported once, by the layer that handles it: at the end of a
// node, or by the command. A step inside a node only reports that it failed.
package event

import (
	"time"

	"github.com/sntns/nemo/pkg/errdefs"
)

// Event is one thing that happened. A component fills the fields that it knows.
// The event bus of the command adds the time, the stack, the operation, and the node
// of a run.
type Event struct {
	Time time.Time `json:"time"`
	// Stack and Operation identify the command, for a program that runs several
	// of them, like a Terraform provider.
	Stack     string `json:"stack,omitempty"`
	Operation string `json:"operation,omitempty"`
	Kind      Kind   `json:"kind"`
	// NodeID is the node of the plan: installation:api, network:shop_default.
	NodeID string `json:"nodeId,omitempty"`
	// RunID is the run of an installer.
	RunID string `json:"runId,omitempty"`
	// Resource is what a step inside a node works on: service:shop_api,
	// lock:shop.
	Resource string `json:"resource,omitempty"`
	Action   Action `json:"action,omitempty"`
	Status   Status `json:"status,omitempty"`
	// Text tells the user more: a cause, a progress, an error.
	Text string `json:"text,omitempty"`
	// Reason is the error that the installer of a node reported. It is empty if
	// the installer reported none, and only its last log lines can then tell
	// why it failed.
	Reason string `json:"reason,omitempty"`
	// Remedy is what to do about a warning, or nil. Each front end writes it in its
	// own words.
	Remedy *errdefs.Remedy `json:"remedy,omitempty"`
	// Current and Total are how far the step is. In a Plan event, Total is the number of
	// services of the installation.
	Current int64 `json:"current,omitempty"`
	Total   int64 `json:"total,omitempty"`
}

// Kind is the kind of an event.
type Kind string

const (
	// Step is the start, the progress or the end of an operation that takes time.
	Step Kind = "step"
	// Plan is what a node will do, and why. It comes before anything is changed.
	Plan Kind = "plan"
	// Log is a line that an installer printed.
	Log Kind = "log"
	// Warning is something that the user must know but that stops nothing.
	// NodeID tells what it is about, and Text does not repeat it.
	Warning Kind = "warning"
)

// Action is what a step does, as an infinitive. For a node, it is the action of
// the plan. A plugin may have its own actions, which a front end shows as they
// are.
type Action string

// These are the actions of nemo. The step of a command has the name of the
// command: up, down, plan, logs, invoke, status, forget or move.
const (
	ActionConnect Action = "connect"
	ActionObserve Action = "observe"
	ActionRead    Action = "read"
	ActionPull    Action = "pull"
	ActionPush    Action = "push"
	ActionCopy    Action = "copy"
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionWait    Action = "wait"
	ActionStatus  Action = "status"
	ActionForget  Action = "forget"
	ActionMove    Action = "move"
)
