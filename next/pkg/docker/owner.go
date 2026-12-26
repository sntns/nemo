package docker

import "fmt"

// HasLabels reports whether an object has all these labels. gill gives the labels
// of the stack to every object that it creates: it must not touch an object that
// does not have them.
func HasLabels(objectLabels, expectedLabels map[string]string) bool {
	for label, value := range expectedLabels {
		if objectLabels[label] != value {
			return false
		}
	}
	return true
}

// NewNotOwnedError returns the error of an object that exists outside the stack,
// under the name of an object to create.
func NewNotOwnedError(kind, name, stackName string) error {
	return fmt.Errorf("%s %s already exists but does not belong to stack %s: remove it, or give another name to the %s of the bundle", kind, name, stackName, kind)
}
