package docker

import (
	"strings"

	"github.com/containerd/errdefs"
)

// IsNotFound reports whether Docker answered that the object does not exist.
func IsNotFound(err error) bool {
	return errdefs.IsNotFound(err)
}

// IsInUse reports whether Docker refused to remove an object because something
// uses it.
func IsInUse(err error) bool {
	if errdefs.IsConflict(err) {
		return true
	}
	// Docker gives other kinds to some of these errors: only their text tells.
	message := err.Error()
	return strings.Contains(message, "in use") || strings.Contains(message, "active endpoints")
}
