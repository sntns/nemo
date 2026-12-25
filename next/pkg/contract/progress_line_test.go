package contract_test

import (
	"bytes"
	"testing"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/event"
)

func TestProgressSink(t *testing.T) {
	var out bytes.Buffer
	sink := contract.NewProgressSink(&out)

	sink.Emit(event.Event{Kind: event.Step, Resource: "service:shop_api", Status: event.Failed, Text: "exited with 1"})
	sink.Emit(event.Event{Kind: event.Step, Resource: "volume:shop_data", Status: event.Done})
	sink.Emit(event.Event{Kind: event.Warning, Resource: "shop_api", Text: "no systemd"})
	sink.Emit(event.Event{Kind: event.Log, Text: "migrating"})

	expected := `{"kind":"service","id":"shop_api","status":"failed","error":"exited with 1"}
{"kind":"object","id":"volume:shop_data","status":"done"}
{"kind":"warning","id":"shop_api","text":"no systemd"}
migrating
`
	if out.String() != expected {
		t.Errorf("expected %s, got %s", expected, out.String())
	}
}

// nemo reads back the event that gill printed.
func TestProgressLineToEvent(t *testing.T) {
	tests := []struct {
		name  string
		event event.Event
	}{
		{
			name:  "service at work",
			event: event.Event{Kind: event.Step, Resource: "service:shop_api", Status: event.Working, Text: "1/2 replicas", Current: 1, Total: 2},
		},
		{
			name:  "service that failed",
			event: event.Event{Kind: event.Step, Resource: "service:shop_api", Status: event.Failed, Text: "exited with 1"},
		},
		{
			name:  "job",
			event: event.Event{Kind: event.Step, Resource: "job:migrate", Status: event.Done},
		},
		{
			name:  "phase",
			event: event.Event{Kind: event.Step, Resource: "phase:render", Status: event.Unchanged},
		},
		{
			name:  "volume",
			event: event.Event{Kind: event.Step, Resource: "volume:shop_data", Status: event.Done},
		},
		{
			name:  "warning",
			event: event.Event{Kind: event.Warning, Resource: "shop_api", Text: "a healthcheck needs systemd"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			contract.NewProgressSink(&out).Emit(tc.event)

			progressLine, ok := contract.ParseProgressLine(bytes.TrimSpace(out.Bytes()))

			if !ok {
				t.Fatalf("expected a line of gill, got %s", out.String())
			}
			if progressLine.ToEvent() != tc.event {
				t.Errorf("expected %+v, got %+v from %s", tc.event, progressLine.ToEvent(), out.String())
			}
		})
	}
}

// What a bundle prints of its own is its log, in JSON or not.
func TestParseProgressLineOfABundle(t *testing.T) {
	tests := []string{
		`{"level":"error","msg":"no such table"}`,
		`{}`,
		`null`,
		`[1]`,
		`plain`,
	}
	for _, text := range tests {
		t.Run(text, func(t *testing.T) {
			progressLine, ok := contract.ParseProgressLine([]byte(text))
			if ok {
				t.Errorf("expected no line of gill, got %+v", progressLine)
			}
		})
	}
}
