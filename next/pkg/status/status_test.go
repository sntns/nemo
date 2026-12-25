package status_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/status"
)

func TestWorstState(t *testing.T) {
	tests := []struct {
		name     string
		states   []status.State
		expected status.State
	}{
		{name: "all ready", states: []status.State{status.Ready, status.Ready}, expected: status.Ready},
		{name: "pending over ready", states: []status.State{status.Ready, status.Pending}, expected: status.Pending},
		{name: "unknown over pending", states: []status.State{status.Pending, status.Unknown}, expected: status.Unknown},
		{name: "failed over unknown", states: []status.State{status.Unknown, status.Failed, status.Ready}, expected: status.Failed},
		{name: "state of the bundle over ready", states: []status.State{status.Ready, "Degraded"}, expected: "Degraded"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := status.WorstState(tc.states...); got != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, got)
			}
		})
	}
}

func TestIsDrifted(t *testing.T) {
	tests := []struct {
		state    status.State
		expected bool
	}{
		{state: status.Ready, expected: false},
		{state: status.Pending, expected: false},
		{state: status.Unknown, expected: false},
		{state: status.Failed, expected: true},
		{state: "Degraded", expected: true},
	}
	for _, tc := range tests {
		t.Run(string(tc.state), func(t *testing.T) {
			if got := tc.state.IsDrifted(); got != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, got)
			}
		})
	}
}

func TestReportFormatLines(t *testing.T) {
	report, err := status.Parse([]byte(`{"status":"Failed","message":"api failed","components":{
		"web":{"status":"Ready"},
		"api":{"status":"Failed","message":"shop_api 0/2 running"},
		"jobs":{"status":"Ready","components":{"migrate":{"status":"Pending"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"Failed: api failed",
		"api Failed: shop_api 0/2 running",
		"jobs/migrate Pending",
	}
	if lines := report.FormatLines(); !slices.Equal(lines, expected) {
		t.Fatalf("expected %q, got %q", expected, lines)
	}
}

func TestParseWithoutStatus(t *testing.T) {
	if _, err := status.Parse([]byte(`{"message":"no status"}`)); err == nil {
		t.Fatal("expected an error")
	}
}
