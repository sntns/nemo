package records

// Output is the last known value of an output.
type Output struct {
	// Value is nil if no run could read it.
	Value *Value `json:"value,omitempty"`
	// RunID is the run that wrote Value.
	RunID string `json:"runId,omitempty"`
	// LostRunID is a later run that may have changed the value, but whose value
	// was lost.
	LostRunID string `json:"lostRunId,omitempty"`
}
