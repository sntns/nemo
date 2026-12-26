package records

import (
	"fmt"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// LockInfo describes the command that has the lock. A backend saves it with the
// lock, and returns it in a LockError.
type LockInfo struct {
	ID        string    `json:"id"`
	Operation string    `json:"operation"`
	Who       string    `json:"who"`
	PID       int       `json:"pid,omitempty"`
	Version   string    `json:"version"`
	Created   time.Time `json:"created"`
}

// LockError is returned when another nemo has the lock.
type LockError struct {
	// Stack is set by nemo: a backend does not know the name of the stack.
	Stack string
	// Location is the place of the locked records. It is set by nemo too.
	Location string
	// Info is empty if the backend could not read it.
	Info LockInfo
	// OutlivesProcess is true if the lock remains when its nemo is killed. The
	// user must then remove it with nemo stack unlock.
	OutlivesProcess bool
}

func (e *LockError) Error() string {
	message := fmt.Sprintf("stack %s is locked by %s", e.Stack, e.DescribeHolder())
	if e.Info.ID != "" {
		message += " (lock ID: " + e.Info.ID + ")"
	}
	return message
}

// Is makes a LockError match errdefs.ErrLocked.
func (e *LockError) Is(target error) bool {
	return target == errdefs.ErrLocked
}

// DescribeHolder returns the command that has the lock, with its user and its
// start time.
func (e *LockError) DescribeHolder() string {
	if e.Info.ID == "" {
		return "another nemo, which could not be identified"
	}
	user := e.Info.Who
	if e.Info.PID != 0 {
		user += fmt.Sprintf(" (pid %d)", e.Info.PID)
	}
	return fmt.Sprintf("nemo %s, run by %s since %s", e.Info.Operation, user, e.Info.Created.Format(time.DateTime))
}
