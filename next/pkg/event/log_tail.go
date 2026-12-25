package event

// LogTail keeps the last lines that the installer of each node printed, to show
// them if the installer fails. It drops them when an event has the Reason of
// the failure.
type LogTail struct {
	MaxLines    int
	linesByNode map[logTailNode][]string
}

type logTailNode struct {
	stack  string
	nodeID string
}

// Emit implements Sink.
func (t *LogTail) Emit(event Event) {
	node := logTailNode{stack: event.Stack, nodeID: event.NodeID}
	if event.Reason != "" {
		delete(t.linesByNode, node)
	}
	if event.Kind != Log {
		return
	}
	if t.linesByNode == nil {
		t.linesByNode = map[logTailNode][]string{}
	}
	lines := append(t.linesByNode[node], event.Text)
	if len(lines) > t.MaxLines {
		lines = lines[len(lines)-t.MaxLines:]
	}
	t.linesByNode[node] = lines
}

// ListLines returns the last lines of the node of an event.
func (t *LogTail) ListLines(event Event) []string {
	return t.linesByNode[logTailNode{stack: event.Stack, nodeID: event.NodeID}]
}
