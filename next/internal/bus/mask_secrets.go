package bus

import (
	"time"

	"github.com/sntns/nemo/next/pkg/event"
)

// MaskSecrets masks these secrets in a text and sanitizes it, for an error about a run that
// has not started: the Bus of the command does not know its secrets yet.
func MaskSecrets(text string, secrets [][]byte) string {
	eventBus := New(event.Discard, "", "", time.Now)
	eventBus.RegisterRun("", "", secrets)
	return eventBus.CleanText(text)
}
