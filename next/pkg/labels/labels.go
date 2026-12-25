// Package labels has the labels and the names that nemo and gill put on what they
// create, to find it later. If one of them changes, what is already installed is
// lost.
package labels

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"strings"
)

const (
	// Stack is the name of the stack.
	Stack = "io.nemo.stack"
	// Bundle is the name of the installed bundle.
	Bundle = "io.nemo.bundle"
	// Version is the version of the installed bundle.
	Version = "io.nemo.version"
	// Orchestrator is the orchestrator that created the object: compose or swarm.
	Orchestrator = "io.nemo.orchestrator"
	// Revision is the revision of the last action that changed the object.
	Revision = "io.nemo.revision"
	// Service is the name of a service in the compose document.
	Service = "io.nemo.service"
	// Hash is the hash of what the object was created from. If the hash of the
	// bundle is different, the object must change.
	Hash = "io.nemo.hash"
	// Config is the key of a Swarm config in the compose document.
	Config = "io.nemo.config"
	// Secret is the key of a Swarm secret in the compose document.
	Secret = "io.nemo.secret"

	// Installation is on every object that an installer creates.
	Installation = "io.nemo.installation"

	// These are only on run objects: a container, or a Job and its Secrets.
	Run         = "io.nemo.run"
	RunStack    = "io.nemo.run-stack"
	RunTarget   = "io.nemo.run-target"
	RunAction   = "io.nemo.run-action"
	RunModifies = "io.nemo.run-modifies"
	RunPrevious = "io.nemo.run-previous"
)

// Merge returns the labels of all the maps. The last map wins.
func Merge(labelMaps ...map[string]string) map[string]string {
	mergedLabels := map[string]string{}
	for _, labelMap := range labelMaps {
		maps.Copy(mergedLabels, labelMap)
	}
	return mergedLabels
}

// HashValue returns a hash that is a valid Kubernetes label, for any value.
func HashValue(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])[:32]
}

// RunDescription is what the labels and the name of a run object say about a run.
type RunDescription struct {
	Stack        string
	Installation string
	RunID        string
	// Target is the kind and the ID of the target, such as "swarm k2x9".
	Target string
	Action string
	// Modifies is true if the action changes what is installed.
	Modifies bool
	// PreviousRunID is empty if there is no previous run.
	PreviousRunID string
}

// NewRunLabels returns the labels of the run object of a run.
func NewRunLabels(run RunDescription) map[string]string {
	runLabels := map[string]string{
		Installation: run.Installation,
		Run:          run.RunID,
		RunStack:     run.Stack,
		RunTarget:    HashValue(run.Target),
		RunAction:    run.Action,
		RunModifies:  "false",
	}
	if run.Modifies {
		runLabels[RunModifies] = "true"
	}
	if run.PreviousRunID != "" {
		runLabels[RunPrevious] = run.PreviousRunID
	}
	return runLabels
}

// NewRunName returns the name of the run object of a run.
//
// The name of a run that modifies has the target and the ID of the previous
// run, and not its own ID. Names are unique on a target. So if two nemos start
// such a run after the same previous run, only one succeeds, even if they have
// different records.
func NewRunName(run RunDescription) string {
	if !run.Modifies {
		return strings.Join([]string{"nemo-run", run.Stack, run.Installation, run.RunID}, ".")
	}
	nameParts := []string{"nemo-run", run.Stack, run.Installation, HashValue(run.Target)[:12]}
	if run.PreviousRunID != "" {
		nameParts = append(nameParts, run.PreviousRunID)
	}
	return strings.Join(nameParts, ".")
}
