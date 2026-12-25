package event_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
)

func TestStatusFromError(t *testing.T) {
	// The error of a connection that timed out matches context.DeadlineExceeded.
	_, timeoutError := net.DialTimeout("tcp", "127.0.0.1:1", time.Nanosecond)

	tests := []struct {
		name     string
		err      error
		expected event.Status
	}{
		{name: "success", err: nil, expected: event.Done},
		{name: "interruption", err: context.Canceled, expected: event.Canceled},
		{name: "timeout", err: timeoutError, expected: event.Failed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := event.StatusFromError(tc.err); got != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, got)
			}
		})
	}
}
