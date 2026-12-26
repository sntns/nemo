package bus

import (
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
)

// What a driver emits has only the ID of its run.
func TestEmit(t *testing.T) {
	var recorder event.Recorder
	eventBus := New(&recorder, "shop", "up", time.Now)
	eventBus.RegisterRun("01", "installation:api", [][]byte{[]byte("hunter2")})
	eventBus.RegisterRun("02", "installation:web", nil)

	eventBus.Emit(event.Event{RunID: "02", Kind: event.Warning, Text: "refused hunter2"})
	eventBus.Emit(event.Event{Kind: event.Warning, Text: "no run, hunter2"})

	events := recorder.Events()
	if events[0].NodeID != "installation:web" {
		t.Errorf("expected the node installation:web for the event of a run, got %q", events[0].NodeID)
	}
	if events[1].NodeID != "" {
		t.Errorf("expected no node for an event without a run, got %q", events[1].NodeID)
	}
	for _, emittedEvent := range events {
		if strings.Contains(emittedEvent.Text, "hunter2") {
			t.Errorf("expected no secret in the text, got %q", emittedEvent.Text)
		}
	}
}

// An installer, or a target, writes to each of these fields.
func TestEmitCleansEachField(t *testing.T) {
	const dirtyText = "\x1b[31mhunter2-of-the-api"
	var recorder event.Recorder
	eventBus := New(&recorder, "shop", "up", time.Now)
	eventBus.RegisterRun("01", "installation:api", [][]byte{[]byte("hunter2-of-the-api")})

	eventBus.Emit(event.Event{
		Kind:     event.Step,
		NodeID:   dirtyText,
		Resource: dirtyText,
		Text:     dirtyText,
		Reason:   dirtyText,
	})

	emittedEvent := recorder.Events()[0]
	if emittedEvent.Resource != "****" {
		t.Errorf("expected a masked resource, got %q", emittedEvent.Resource)
	}
	if emittedEvent.Text != "****" {
		t.Errorf("expected a masked text, got %q", emittedEvent.Text)
	}
	if emittedEvent.Reason != "****" {
		t.Errorf("expected a masked reason, got %q", emittedEvent.Reason)
	}
	if strings.Contains(emittedEvent.NodeID, "\x1b") {
		t.Errorf("expected a node without an escape sequence, got %q", emittedEvent.NodeID)
	}
}

func TestCleanText(t *testing.T) {
	for name, test := range map[string]struct {
		secrets []string
		text    string
		want    string
	}{
		// A random token that is read from a file has such bytes, which the
		// sanitizer replaces.
		"a secret with a control character": {
			secrets: []string{"k3y\x01-rest-of-the-secret"},
			text:    "connecting with k3y\x01-rest-of-the-secret",
			want:    "connecting with ****",
		},
		"a secret with invalid UTF-8": {
			secrets: []string{"tok\xff\xfeen-rest-of-the-secret"},
			text:    "connecting with tok\xff\xfeen-rest-of-the-secret",
			want:    "connecting with ****",
		},
		"a secret with a carriage return": {
			secrets: []string{"pass\rword-rest-of-the-secret"},
			text:    "connecting with pass\rword-rest-of-the-secret",
			want:    "connecting with ****",
		},
		// To sanitize first would remove the start of the secret with the escape
		// sequence, and leave the rest unknown.
		"a secret that ends an escape sequence": {
			secrets: []string{"1m-rest-of-the-secret"},
			text:    "connecting with \x1b[31m-rest-of-the-secret",
			want:    "connecting with ",
		},
		"a secret with an escape sequence inside the text": {
			secrets: []string{"all-the-rest-of-the-secret"},
			text:    "connecting with all-the-\x1b[0mrest-of-the-secret",
			want:    "connecting with ****",
		},
		"a secret that is the start of another one": {
			secrets: []string{"pass", "password123"},
			text:    "login password123 then pass",
			want:    "login **** then ****",
		},
		"a line of a secret that has several": {
			secrets: []string{"-----BEGIN KEY-----\nc2VjcmV0\n-----END KEY-----\n"},
			text:    "c2VjcmV0",
			want:    "****",
		},
		"an empty secret, and one that is an escape sequence": {
			secrets: []string{"", "\x1b[0m"},
			text:    "nothing",
			want:    "nothing",
		},
		"a secret file, whose brackets are no secret": {
			secrets: []string{"{\n  \"key\": \"AKIA-SECRET\"\n}\n", "pin"},
			text:    `{"said": {}}, {"key": "AKIA-SECRET"}, pin`,
			want:    `{"said": {}}, {****}, ****`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var secrets [][]byte
			for _, secret := range test.secrets {
				secrets = append(secrets, []byte(secret))
			}
			eventBus := New(event.Discard, "shop", "up", time.Now)
			eventBus.RegisterRun("01", "installation:api", secrets)

			cleanedText := eventBus.CleanText(test.text)
			if strings.Contains(cleanedText, "rest-of-the-secret") {
				t.Errorf("expected no secret in the text, got %q", cleanedText)
			}
			if cleanedText != test.want {
				t.Errorf("expected %q, got %q", test.want, cleanedText)
			}
		})
	}
}
