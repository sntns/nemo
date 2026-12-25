package event_test

import (
	"encoding/json"
	"testing"

	"github.com/sntns/nemo/next/pkg/event"
)

// Programs read this JSON, from --progress json.
func TestEventJSON(t *testing.T) {
	tests := []struct {
		name     string
		event    event.Event
		expected string
	}{
		{
			name: "step",
			event: event.Event{
				Kind:      event.Step,
				Stack:     "shop",
				Operation: "up",
				Action:    event.ActionConnect,
				Status:    event.Working,
			},
			expected: `{"time":"0001-01-01T00:00:00Z","stack":"shop","operation":"up","kind":"step","action":"connect","status":"working"}`,
		},
		{
			name: "plan",
			event: event.Event{
				Kind:   event.Plan,
				NodeID: "installation:api",
				Action: "install",
				Text:   "not installed",
			},
			expected: `{"time":"0001-01-01T00:00:00Z","kind":"plan","nodeId":"installation:api","action":"install","text":"not installed"}`,
		},
		{
			name: "log",
			event: event.Event{
				Kind: event.Log,
				Text: "ready",
			},
			expected: `{"time":"0001-01-01T00:00:00Z","kind":"log","text":"ready"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			eventJSON, err := json.Marshal(tc.event)
			if err != nil {
				t.Fatal(err)
			}
			if string(eventJSON) != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, eventJSON)
			}
		})
	}
}
