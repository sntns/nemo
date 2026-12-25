// Package status reads the output of the action io.cnab.status of a bundle
// (cnab-spec 804): the status of the bundle, and of each of its components.
package status

const (
	// Action is the name of the action in CNAB.
	Action = "io.cnab.status"
	// PorterAction is the name of the same action in Porter.
	PorterAction = "status"
	// Output is the name of the output that the action writes.
	Output = "status"
)

// IsStatusAction reports whether an action is the status action, under either
// name.
func IsStatusAction(action string) bool {
	return action == Action || action == PorterAction
}

// State is the state of a bundle or of a component. CNAB defines Ready, Pending
// and Failed; a bundle may have others.
type State string

const (
	Ready   State = "Ready"
	Pending State = "Pending"
	Failed  State = "Failed"
	// Unknown is not in CNAB: nemo uses it when the action could not run, or when
	// its output cannot be read.
	Unknown State = "unknown"
)

// IsDrifted reports whether a plan with the policy on-change upgrades an
// installation in this state. It does for Failed, and for a state that only the
// bundle defines.
func (s State) IsDrifted() bool {
	return s != Ready && s != Pending && s != Unknown
}

// WorstState returns the worst of the states, or Ready if there is none.
func WorstState(states ...State) State {
	worstState := Ready
	for _, state := range states {
		if state.rank() > worstState.rank() {
			worstState = state
		}
	}
	return worstState
}

// rank orders the states from the best to the worst.
func (s State) rank() int {
	switch s {
	case Ready:
		return 0
	case Pending:
		return 1
	case Unknown:
		return 2
	default:
		return 3
	}
}
