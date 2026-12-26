package main

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/event"
)

func TestPrintEvent(t *testing.T) {
	testCases := map[string]struct {
		printedEvent event.Event
		expectedLine string
	}{
		"a step": {
			printedEvent: event.Event{
				Kind:     event.Step,
				Resource: "service:api",
				Status:   event.Done,
				Text:     "1/1 running",
			},
			expectedLine: "service api: done 1/1 running\n",
		},
		"a step without a text": {
			printedEvent: event.Event{
				Kind:     event.Step,
				Resource: "network:shop_default",
				Status:   event.Unchanged,
			},
			expectedLine: "network shop_default: unchanged\n",
		},
		"a warning about a place of the compose document": {
			printedEvent: event.Event{
				Kind:     event.Warning,
				Resource: "services.api.deploy.placement",
				Text:     "ignored: Compose runs on one host",
			},
			expectedLine: "services.api.deploy.placement: warning ignored: Compose runs on one host\n",
		},
		"a warning about the whole action": {
			printedEvent: event.Event{
				Kind: event.Warning,
				Text: "the compose document cannot be loaded",
			},
			expectedLine: "warning: the compose document cannot be loaded\n",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			var output strings.Builder
			printEvent(&output, testCase.printedEvent)
			if output.String() != testCase.expectedLine {
				t.Errorf("expected %q, got %q", testCase.expectedLine, output.String())
			}
		})
	}
}
