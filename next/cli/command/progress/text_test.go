package progress

import (
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/event"
)

// An installer that was stopped may have installed half of its bundle: it must
// not read like one that never started.
func TestTextPrinterCanceled(t *testing.T) {
	lines := printEvents(t, []event.Event{
		{Kind: event.Step, NodeID: "installation:database", Action: "install", Status: event.Working},
		{Kind: event.Step, NodeID: "installation:database", Action: "install", Status: event.Canceled, Text: "stopped"},
		{Kind: event.Step, NodeID: "installation:api", Action: "install", Status: event.Canceled},
	})
	expected := []string{
		"database: installing",
		"database: install canceled: stopped",
		"api: not started",
	}
	if !slices.Equal(lines, expected) {
		t.Errorf("expected %q, got %q", expected, lines)
	}
}

// A warning of an installer is about a place in the compose document.
func TestTextPrinterWarnings(t *testing.T) {
	lines := printEvents(t, []event.Event{
		{Kind: event.Warning, Text: "the records are locked"},
		{Kind: event.Warning, NodeID: "installation:api", Text: "last run unknown"},
		{Kind: event.Warning, NodeID: "installation:api", Resource: "services.api.deploy.placement", Text: "ignored: Compose runs on one host"},
	})
	expected := []string{
		"warning: shop: the records are locked",
		"warning: api: last run unknown",
		"warning: api: services.api.deploy.placement: ignored: Compose runs on one host",
	}
	if !slices.Equal(lines, expected) {
		t.Errorf("expected %q, got %q", expected, lines)
	}
}

func TestTextPrinterImageNames(t *testing.T) {
	gill := "gill@sha256:" + strings.Repeat("a", 64)
	busybox := "busybox@sha256:" + strings.Repeat("d", 64)
	// Two images of one name are told apart by their digest.
	oldAPI := "shop/api@sha256:" + strings.Repeat("b", 64)
	newAPI := "shop/api@sha256:" + strings.Repeat("c", 64)

	lines := printEvents(t, []event.Event{
		{Kind: event.Plan, NodeID: "load:" + gill, Action: "load"},
		{Kind: event.Plan, NodeID: "load:" + oldAPI, Action: "load"},
		{Kind: event.Plan, NodeID: "load:" + newAPI, Action: "load"},
		{Kind: event.Plan, NodeID: "installation:api", Action: "install"},
		{Kind: event.Step, NodeID: "load:" + gill, Action: "load", Status: event.Working},
		{Kind: event.Step, NodeID: "load:" + newAPI, Action: "load", Status: event.Done},
		{Kind: event.Step, NodeID: "image:" + gill, Action: "remove", Status: event.Done},
		{Kind: event.Step, NodeID: "installation:api", Resource: "image:" + busybox, Action: event.ActionPull, Status: event.Working},
	})
	expected := []string{
		"plan: shop: load 3 images that the target does not have",
		"plan: api: install",
		"image gill: loading",
		"image shop/api@sha256:cccccccccccc: loaded",
		"image gill: removed",
		"api: pulling image busybox",
	}
	if !slices.Equal(lines, expected) {
		t.Errorf("expected %q, got %q", expected, lines)
	}
}

// printEvents returns what the text printer prints for the events of shop,
// without the time.
func printEvents(t *testing.T, events []event.Event) []string {
	t.Helper()
	var out strings.Builder
	printer := NewTextPrinter(&out)
	for _, e := range events {
		e.Stack = "shop"
		e.Operation = "up"
		printer.Emit(e)
	}
	printer.heartbeat.Stop()

	var lines []string
	for line := range strings.Lines(out.String()) {
		_, text, _ := strings.Cut(strings.TrimSpace(line), " ")
		lines = append(lines, text)
	}
	return lines
}
