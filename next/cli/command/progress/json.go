package progress

import (
	"encoding/json"
	"io"

	"github.com/sntns/nemo/next/pkg/event"
)

// NewJSONPrinter returns a sink that prints each event as a line of JSON.
func NewJSONPrinter(out io.Writer) event.Sink {
	encoder := json.NewEncoder(out)
	return event.SinkFunc(func(e event.Event) {
		_ = encoder.Encode(e) //nolint:errcheck // a reader that is gone does not stop the command
	})
}
