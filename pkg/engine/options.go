package engine

import (
	"time"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
)

// DefaultLockTimeout is how long a command waits for the lock of a stack.
const DefaultLockTimeout = time.Minute

// DefaultParallelism is how many installers and changes of the target run at once, and how
// many images are sent to the target at once. Terraform runs as many operations at once by
// default.
const DefaultParallelism = 10

// Option is an option of New.
type Option func(*Engine) error

// WithPlugins sets the plugins of the engine. It is required.
func WithPlugins(plugins Plugins) Option {
	return func(e *Engine) error {
		e.plugins = plugins
		return nil
	}
}

// WithHome sets the folder of the records of the stacks whose manifest gives no place for
// them. The provider sets none.
func WithHome(home string) Option {
	return func(e *Engine) error {
		e.home = home
		return nil
	}
}

// WithEvents sets the sink of the calls that have none. The events have their stack,
// their operation and their time, and no secret. The sink receives the events of a
// call one at a time.
func WithEvents(sink event.Sink) Option {
	return func(e *Engine) error {
		e.events = event.SinkOrDiscard(sink)
		return nil
	}
}

// WithLockTimeout sets how long a command waits for the lock of a stack, and for the
// installers of another command that still run.
func WithLockTimeout(timeout time.Duration) Option {
	return func(e *Engine) error {
		e.lockTimeout = timeout
		return nil
	}
}

// WithParallelism sets how many installers and changes of the target run at once, for all
// the calls together, and how many images each call sends to the target at once.
func WithParallelism(parallelism int) Option {
	return func(e *Engine) error {
		if parallelism < 1 {
			return errdefs.Errorf(errdefs.ErrInvalid, "invalid parallelism %d: must be at least 1", parallelism)
		}
		e.slots = make(chan struct{}, parallelism)
		return nil
	}
}

// WithClock sets the clock, for tests.
func WithClock(now func() time.Time) Option {
	return func(e *Engine) error {
		if now == nil {
			return errdefs.Errorf(errdefs.ErrInvalid, "the clock is nil")
		}
		e.now = now
		return nil
	}
}

// WithVersion sets the version of nemo that is written in the records and in the locks.
func WithVersion(version string) Option {
	return func(e *Engine) error {
		e.version = "nemo " + version
		return nil
	}
}
