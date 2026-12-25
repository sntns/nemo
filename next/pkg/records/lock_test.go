package records_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestLockError(t *testing.T) {
	created := time.Date(2026, 5, 4, 9, 30, 0, 0, time.UTC)
	tests := []struct {
		name      string
		lockError *records.LockError
		expected  string
	}{
		{
			name: "holder",
			lockError: &records.LockError{
				Stack: "shop",
				Info:  records.LockInfo{ID: "7", Operation: "up", Who: "ana@mac", PID: 41, Created: created},
			},
			expected: "stack shop is locked by nemo up, run by ana@mac (pid 41) since 2026-05-04 09:30:00 (lock ID: 7)",
		},
		{
			name: "holder without a PID",
			lockError: &records.LockError{
				Stack: "shop",
				Info:  records.LockInfo{ID: "7", Operation: "up", Who: "ci", Created: created},
			},
			expected: "stack shop is locked by nemo up, run by ci since 2026-05-04 09:30:00 (lock ID: 7)",
		},
		{
			name:      "unknown holder",
			lockError: &records.LockError{Stack: "shop", OutlivesProcess: true},
			expected:  "stack shop is locked by another nemo, which could not be identified",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.lockError.Error() != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, tc.lockError.Error())
			}
			if !errors.Is(tc.lockError, errdefs.ErrLocked) {
				t.Error("expected an ErrLocked")
			}
		})
	}
}

// Another version of nemo reads this lock.
func TestLockInfoJSON(t *testing.T) {
	lockInfo := records.LockInfo{
		ID:        "01B",
		Operation: "up",
		Who:       "ana@mac",
		PID:       42,
		Version:   "1.0.0",
		Created:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	lockInfoJSON, err := json.Marshal(lockInfo)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"id":"01B","operation":"up","who":"ana@mac","pid":42,"version":"1.0.0","created":"2026-01-02T03:04:05Z"}`
	if string(lockInfoJSON) != expected {
		t.Errorf("expected %s, got %s", expected, lockInfoJSON)
	}
}
