// Package records has the records of a stack: what nemo remembers about a stack
// that it installed. There is one JSON document per stack, like the state of
// Terraform. The document has what is installed, the inputs, the last runs, and
// the outputs in clear. It never has the value of a credential or of a secret
// parameter, nor what is needed to reach a target: it only has its address, to
// show it.
//
// Store is the interface to the place where the document is saved. The
// package internal/store reads and writes the document through it.
package records

import (
	"encoding/json"
	"time"

	"github.com/sntns/nemo/pkg/target"
)

// SchemaVersion increases when a key of the document is renamed or changes its
// meaning.
const SchemaVersion = 1

// TargetID identifies a target: "swarm k2x9".
type TargetID = target.Identity

// StackRecords is the document that has the records of a stack.
type StackRecords struct {
	SchemaVersion int `json:"schemaVersion"`
	// Serial is incremented each time the document is written.
	Serial int64 `json:"serial"`
	// Writer is the user and the nemo version of the last write.
	Writer string `json:"writer"`
	Name   string `json:"name"`
	// Installations has the installations of the selected target, which is the
	// target of the last command, and those that are on no target. No field has
	// the selected target: it is the TargetID of these installations.
	Installations map[string]*Installation `json:"installations"`
	// LastOperation is the last up or down on the selected target.
	LastOperation Operation `json:"lastOperation,omitzero"`
	// OtherTargets has the records of every other target. The key is the text
	// of its ID, such as "swarm k2x9". The same stack on two Dockers is two
	// separate stacks, as with docker compose.
	OtherTargets map[string]*TargetRecords `json:"otherTargets,omitempty"`
	// Addresses has the address that the last up or down of each target used. The
	// key is the text of its ID. nemo shows it to the user and never connects to it:
	// anybody who can write the records can change it.
	Addresses map[string]target.Address `json:"addresses,omitempty"`
	// Bundles has the bundle.json of the installations, by digest.
	Bundles map[string]json.RawMessage `json:"bundles,omitempty"`
}

// TargetRecords is the part of a stack that is on one target.
type TargetRecords struct {
	Installations map[string]*Installation `json:"installations"`
	LastOperation Operation                `json:"lastOperation,omitzero"`
}

// Operation is an up or a down of the stack.
type Operation struct {
	Name   string    `json:"name"`
	Status RunStatus `json:"status"`
	User   string    `json:"user,omitempty"`
	Time   time.Time `json:"time,omitzero"`
}
