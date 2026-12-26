// Package bus is the event.Sink of one command. It adds to each event what its
// emitter does not know: the time, the stack, the node of a run. It masks in
// each text the secrets that the command was given.
package bus

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/sntns/nemo/next/internal/sanitize"
	"github.com/sntns/nemo/next/pkg/event"
)

const (
	secretMask          = "****"
	maxTextLength       = 64 << 10
	minSecretLineLength = 4
)

// Bus passes the events to the front end, one at a time.
type Bus struct {
	stack     string
	operation string
	now       func() time.Time

	mu           sync.Mutex
	sink         event.Sink
	nodeIDsByRun map[string]string
	secrets      [][]byte
	// secretMasker masks the secrets in a text as it was written, and
	// sanitizedSecretMasker in a text that is sanitized.
	secretMasker          *strings.Replacer
	sanitizedSecretMasker *strings.Replacer
}

// New returns the Bus of an operation on a stack, which passes the events to sink.
func New(sink event.Sink, stack, operation string, now func() time.Time) *Bus {
	return &Bus{
		stack:                 stack,
		operation:             operation,
		now:                   now,
		sink:                  sink,
		nodeIDsByRun:          map[string]string{},
		secretMasker:          newSecretMasker(nil),
		sanitizedSecretMasker: newSecretMasker(nil),
	}
}

// RegisterRun gives the node that a run belongs to, and the secrets that the run is given.
func (b *Bus) RegisterRun(runID, nodeID string, secrets [][]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.nodeIDsByRun[runID] = nodeID
	b.secrets = append(b.secrets, secrets...)

	var secretForms []string
	var sanitizedSecretForms []string
	for _, secret := range b.secrets {
		for _, secretForm := range listSecretForms(string(secret)) {
			secretForms = append(secretForms, secretForm)
			sanitizedSecretForms = append(sanitizedSecretForms, sanitize.Text(secretForm))
		}
	}
	b.secretMasker = newSecretMasker(secretForms)
	b.sanitizedSecretMasker = newSecretMasker(sanitizedSecretForms)
}

// Emit completes an event, masks its secrets and passes it on.
func (b *Bus) Emit(emittedEvent event.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()

	emittedEvent.Time = b.now()
	emittedEvent.Stack = b.stack
	emittedEvent.Operation = b.operation
	if emittedEvent.NodeID == "" {
		emittedEvent.NodeID = b.nodeIDsByRun[emittedEvent.RunID]
	}
	emittedEvent.NodeID = sanitize.Text(emittedEvent.NodeID)
	emittedEvent.Resource = b.cleanText(emittedEvent.Resource)
	emittedEvent.Text = b.cleanText(emittedEvent.Text)
	emittedEvent.Reason = b.cleanText(emittedEvent.Reason)
	b.sink.Emit(emittedEvent)
}

// CleanText returns a text as an event would show it, for an error or a message
// that no event carries.
func (b *Bus) CleanText(text string) string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.cleanText(text)
}

// cleanText masks the secrets of a text and sanitizes it. The caller holds the lock.
func (b *Bus) cleanText(text string) string {
	// The secrets are masked before and after the text is sanitized: a control byte
	// inside a secret, or an escape sequence around it, would let a part through.
	cleanedText := b.secretMasker.Replace(text)
	cleanedText = sanitize.Text(cleanedText)
	cleanedText = b.sanitizedSecretMasker.Replace(cleanedText)
	// The text is cut last: half a secret would not be recognized.
	if len(cleanedText) > maxTextLength {
		cleanedText = strings.ToValidUTF8(cleanedText[:maxTextLength], "") + " [truncated]"
	}
	return cleanedText
}

// listSecretForms returns the ways a secret may be written in a text: each of its
// lines, as it is and as JSON escapes it, with or without the escapes of HTML
// and of non-ASCII characters. An installer prints a text line by line, so each line of a
// secret is masked alone.
func listSecretForms(secret string) []string {
	var lines []string
	var longLines []string
	for line := range strings.Lines(secret) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines = append(lines, line)
		if len(line) >= minSecretLineLength {
			longLines = append(longLines, line)
		}
	}
	// Masking the short lines of a file, a bracket for example, would spoil every text.
	if len(longLines) > 0 {
		lines = longLines
	}

	var secretForms []string
	for _, line := range lines {
		secretForms = append(secretForms, line)
		for _, escapeHTML := range []bool{true, false} {
			var encodedLine strings.Builder
			encoder := json.NewEncoder(&encodedLine)
			encoder.SetEscapeHTML(escapeHTML)
			if err := encoder.Encode(line); err != nil {
				continue
			}
			escapedLine := strings.TrimPrefix(encodedLine.String(), `"`)
			escapedLine = strings.TrimSuffix(escapedLine, "\"\n")
			secretForms = append(secretForms, escapedLine)
			secretForms = append(secretForms, escapeNonASCII(escapedLine))
		}
	}
	slices.Sort(secretForms)
	return slices.Compact(secretForms)
}

// escapeNonASCII writes each non-ASCII character as JSON may: \u00e9.
func escapeNonASCII(text string) string {
	var escapedText strings.Builder
	for _, character := range text {
		if character < utf8.RuneSelf {
			escapedText.WriteRune(character)
			continue
		}
		for _, codeUnit := range utf16.Encode([]rune{character}) {
			fmt.Fprintf(&escapedText, `\u%04x`, codeUnit)
		}
	}
	return escapedText.String()
}
