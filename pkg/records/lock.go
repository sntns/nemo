package records

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sntns/nemo/pkg/errdefs"
)

// LockInfo describes the command that has the lock. A store saves it with the
// lock, and returns it in a LockError.
type LockInfo struct {
	ID        string    `json:"id"`
	Operation string    `json:"operation"`
	Who       string    `json:"who"`
	PID       int       `json:"pid,omitempty"`
	Version   string    `json:"version"`
	Created   time.Time `json:"created"`
}

// Other people can write a lock. Its ID is shown in a command to copy.
var lockIDPattern = regexp.MustCompile(`^[0-9A-Za-z]+$`)

// DecodeLockInfo reads the LockInfo that a store saved. It returns an error if the ID is not
// one that nemo gives. The other texts are for a person: each character of them that cannot
// be printed on a line is replaced with U+FFFD.
func DecodeLockInfo(lockContent []byte) (LockInfo, error) {
	var info LockInfo
	if err := json.Unmarshal(lockContent, &info); err != nil {
		return LockInfo{}, err
	}
	if !lockIDPattern.MatchString(info.ID) {
		return LockInfo{}, fmt.Errorf("%q is not the ID of a lock", info.ID)
	}
	info.Operation = replaceUnprintable(info.Operation)
	info.Who = replaceUnprintable(info.Who)
	info.Version = replaceUnprintable(info.Version)
	return info, nil
}

func replaceUnprintable(text string) string {
	return strings.Map(func(character rune) rune {
		if !unicode.IsPrint(character) {
			return utf8.RuneError
		}
		return character
	}, text)
}

// LockError is returned when another nemo has the lock.
type LockError struct {
	// Stack is set by nemo: a store does not know the name of the stack.
	Stack string
	// Location is the place of the locked records. It is set by nemo too.
	Location string
	// Info is empty if the store could not read it.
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
