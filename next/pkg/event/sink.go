package event

// Sink receives the events of a command, one at a time. The command waits until
// Emit returns, but the installers do not.
type Sink interface {
	Emit(Event)
}

// SinkFunc is a function used as a Sink.
type SinkFunc func(Event)

// Emit calls the function.
func (f SinkFunc) Emit(event Event) {
	f(event)
}

// Discard is a Sink that ignores every event.
var Discard Sink = SinkFunc(func(Event) {})

// SinkOrDiscard returns the sink, or Discard if it is nil.
func SinkOrDiscard(sink Sink) Sink {
	if sink == nil {
		return Discard
	}
	return sink
}
