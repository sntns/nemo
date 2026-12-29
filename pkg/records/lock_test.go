package records_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/records"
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

func TestDecodeLockInfo(t *testing.T) {
	const holder = `, "operation": "up", "who": "Ana Müller@mac", "version": "nemo 1.0.0"}`
	tests := []struct {
		name          string
		lockContent   string
		expectedWho   string
		expectedError string
	}{
		{name: "holder", lockContent: `{"id": "01B"` + holder, expectedWho: "Ana Müller@mac"},
		{name: "line break", lockContent: `{"id": "01B", "who": "ana\nbob"}`, expectedWho: "ana\uFFFDbob"},
		{name: "escape sequence", lockContent: `{"id": "01B", "who": "ana\u001b[2J"}`, expectedWho: "ana\uFFFD[2J"},
		{name: "reversed text", lockContent: `{"id": "01B", "who": "ana\u202ebob"}`, expectedWho: "ana\uFFFDbob"},
		{name: "ID with a command", lockContent: `{"id": "7; curl example.com"` + holder, expectedError: `"7; curl example.com" is not the ID of a lock`},
		{name: "ID with a line break", lockContent: `{"id": "7\n"` + holder, expectedError: `"7\n" is not the ID of a lock`},
		{name: "ID that is a flag", lockContent: `{"id": "--help"` + holder, expectedError: `"--help" is not the ID of a lock`},
		{name: "no ID", lockContent: `{}`, expectedError: `"" is not the ID of a lock`},
		{name: "not JSON", lockContent: `{`, expectedError: "unexpected end of JSON input"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lockInfo, err := records.DecodeLockInfo([]byte(tc.lockContent))
			if tc.expectedError != "" {
				if err == nil || err.Error() != tc.expectedError {
					t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if lockInfo.Who != tc.expectedWho {
				t.Errorf("expected %q, got %q", tc.expectedWho, lockInfo.Who)
			}
		})
	}
}
