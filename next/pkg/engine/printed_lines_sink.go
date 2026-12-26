package engine

import (
	"slices"
	"sync"

	"github.com/sntns/nemo/next/pkg/event"
)

// printedLinesSink forwards the events, and keeps the last lines that each node printed.
type printedLinesSink struct {
	callEvents event.Sink

	mutex   sync.Mutex
	logTail event.LogTail
}

func (s *printedLinesSink) Emit(emittedEvent event.Event) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.callEvents.Emit(emittedEvent)
	s.logTail.Emit(emittedEvent)
}

func (s *printedLinesSink) listLines(stackName, nodeID string) []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return slices.Clone(s.logTail.ListLines(event.Event{
		Stack:  stackName,
		NodeID: nodeID,
	}))
}
