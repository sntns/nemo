package runner

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/event"
)

func TestInstallerOutput(t *testing.T) {
	const failedServiceLine = `{"kind":"service","id":"shop_api","status":"failed","error":"exited with 1"}`
	tests := []struct {
		name              string
		printed           string
		isBuiltByNemo     bool
		expectedReason    string
		expectedUnchanged bool
		expectedEvents    []event.Event
	}{
		{
			name:              "unchanged",
			printed:           `{"kind":"unchanged"}` + "\n",
			isBuiltByNemo:     true,
			expectedUnchanged: true,
		},
		{
			// Another tool may print the same JSON of something else.
			name:    "unchanged, from another tool",
			printed: `{"kind":"unchanged"}` + "\n",
			expectedEvents: []event.Event{
				{RunID: "01", Kind: event.Log, Text: `{"kind":"unchanged"}`},
			},
		},
		{
			name:           "text and failed service",
			printed:        "pulling\r\n" + failedServiceLine + "\n",
			isBuiltByNemo:  true,
			expectedReason: "service shop_api: exited with 1",
			expectedEvents: []event.Event{
				{RunID: "01", Kind: event.Log, Text: "pulling"},
				{RunID: "01", Kind: event.Step, Resource: "service:shop_api", Status: event.Failed, Text: "exited with 1"},
			},
		},
		{
			name:    "failed service, from another tool",
			printed: failedServiceLine + "\n",
			expectedEvents: []event.Event{
				{RunID: "01", Kind: event.Log, Text: failedServiceLine},
			},
		},
		{
			// It is about the whole run: it is no step.
			name:           "error",
			printed:        `{"kind":"error","error":"no such network"}`,
			isBuiltByNemo:  true,
			expectedReason: "no such network",
		},
		{
			name:    "last line without a line break",
			printed: "panic: no space left",
			expectedEvents: []event.Event{
				{RunID: "01", Kind: event.Log, Text: "panic: no space left"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var events event.Recorder
			output := &installerOutput{
				events:        &events,
				runID:         "01",
				isBuiltByNemo: tc.isBuiltByNemo,
			}
			// A line may come in several writes.
			for _, data := range []string{tc.printed[:3], tc.printed[3:]} {
				if _, err := output.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			output.endLine()

			if output.reason != tc.expectedReason {
				t.Errorf("expected the reason %q, got %q", tc.expectedReason, output.reason)
			}
			if output.unchanged != tc.expectedUnchanged {
				t.Errorf("expected unchanged %v, got %v", tc.expectedUnchanged, output.unchanged)
			}
			if !slices.Equal(events.Events(), tc.expectedEvents) {
				t.Errorf("expected the events %+v, got %+v", tc.expectedEvents, events.Events())
			}
		})
	}
}

// JSON escapes a quote, a backslash, <, > and &: the secret is masked once the line
// is decoded.
func TestInstallerOutputMasksASecretInAProgressLine(t *testing.T) {
	const secret = `p&ss"w0rd<1>`
	line, err := json.Marshal(contract.ProgressLine{
		Kind:   contract.LineKindService,
		ID:     "shop_api",
		Status: "failed",
		Text:   "login refused for " + secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	var events event.Recorder
	eventBus := bus.New(&events, "shop", "up", time.Now)
	eventBus.RegisterRun("01", "installation:api", [][]byte{[]byte(secret)})
	output := &installerOutput{
		events:        eventBus,
		runID:         "01",
		isBuiltByNemo: true,
	}
	if _, err := output.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	output.endLine()

	if len(events.Events()) != 1 {
		t.Fatalf("expected one event, got %+v", events.Events())
	}
	emittedEvent := events.Events()[0]
	if emittedEvent.NodeID != "installation:api" || emittedEvent.Resource != "service:shop_api" {
		t.Errorf("expected the service of api, got %+v", emittedEvent)
	}
	if strings.Contains(emittedEvent.Text, secret) {
		t.Errorf("expected the secret masked, got %q", emittedEvent.Text)
	}
}

func TestInstallerOutputMasksEveryFormOfASecret(t *testing.T) {
	const token = "hunter2-hunter2-hunter2"
	const maxTextLength = 64 << 10
	tests := []struct {
		name    string
		secret  string
		printed string
		// forbidden is a part of the secret that no event may have.
		forbidden string
	}{
		{
			name:      "quote escaped in JSON",
			secret:    `pa"ss-word-long`,
			printed:   `{"msg":"login","password":"pa\"ss-word-long"}`,
			forbidden: `ss-word-long`,
		},
		{
			name:      "HTML characters escaped in JSON",
			secret:    `p&ss<word>-long`,
			printed:   `{"password":"p\u0026ss\u003cword\u003e-long"}`,
			forbidden: `cword`,
		},
		{
			name:      "non-ASCII characters escaped in JSON",
			secret:    `clé-hunter2-😀`,
			printed:   `{"password":"cl\u00e9-hunter2-\ud83d\ude00"}`,
			forbidden: `hunter2`,
		},
		{
			name:      "short lines",
			secret:    "ab1\ncd2\nef3\n",
			printed:   "ab1\ncd2\nef3",
			forbidden: "cd2",
		},
		{
			name:      "file on one line of JSON",
			secret:    "user: admin\npassword: \"quoted\"\n",
			printed:   `{"file":"user: admin\npassword: \"quoted\"\n"}`,
			forbidden: `quoted`,
		},
		{
			name:      "where the text is cut",
			secret:    token,
			printed:   strings.Repeat("x", maxTextLength-12) + token,
			forbidden: "hunter2-",
		},
		{
			name:      "private key",
			secret:    "-----BEGIN KEY-----\nMIIEvQIBADANBgkqhkiG9w0\n-----END KEY-----\n",
			printed:   "-----BEGIN KEY-----\nMIIEvQIBADANBgkqhkiG9w0\n-----END KEY-----",
			forbidden: "MIIEvQIBADANBgkqhkiG9w0",
		},
		{
			name:      "escape sequence inside",
			secret:    token,
			printed:   "hunter2-\x1b[0mhunter2-hunter2",
			forbidden: token,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var events event.Recorder
			eventBus := bus.New(&events, "shop", "up", time.Now)
			eventBus.RegisterRun("01", "installation:database", [][]byte{[]byte(tc.secret)})
			output := &installerOutput{events: eventBus, runID: "01"}
			if _, err := output.Write([]byte(tc.printed + "\n")); err != nil {
				t.Fatal(err)
			}
			output.endLine()

			if len(events.Events()) == 0 {
				t.Fatal("expected an event for each line")
			}
			for _, emittedEvent := range events.Events() {
				index := strings.Index(emittedEvent.Text, tc.forbidden)
				if index >= 0 {
					t.Errorf("expected the secret masked, got %q", emittedEvent.Text[max(0, index-20):])
				}
			}
		})
	}
}
