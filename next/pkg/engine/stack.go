package engine

import (
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// Stack is the stack that a method of the engine works on.
type Stack struct {
	// Manifest describes the stack and how to reach its target. The records do not have
	// the address of the target, so every method that connects to it needs the manifest.
	Manifest *manifest.Manifest
	// Name is the name of the stack if there is no manifest.
	Name string
	// RecordsBackend has the records if the caller keeps them itself, as the provider
	// does in memory. If it is nil, they are in the place that the manifest gives, or
	// else in the home.
	RecordsBackend records.Backend
	// TargetID selects the records of one target. If it is empty, GetRecords selects the
	// target of the last command.
	TargetID records.TargetID
}

func (s Stack) name() string {
	if s.Manifest != nil {
		return s.Manifest.Name
	}
	return s.Name
}
