package event

// RunStep emits the start of a step, runs it, and emits its end.
func RunStep(sink Sink, step Event, run func() error) error {
	endStep := StartStep(sink, step)
	err := run()
	endStep(err)
	return err
}

// StartStep emits the start of a step and returns the function that emits its end,
// which must be called. Use RunStep unless steps overlap.
func StartStep(sink Sink, step Event) (endStep func(error)) {
	step.Kind = Step
	step.Status = Working
	sink.Emit(step)
	return func(err error) {
		step.Status = StatusFromError(err)
		step.Text = ""
		sink.Emit(step)
	}
}
