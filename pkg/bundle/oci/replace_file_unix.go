//go:build unix

package oci

import "github.com/moby/sys/atomicwriter"

// replaceFile writes a file at once: nobody reads half of it.
func replaceFile(path string, content []byte) error {
	return atomicwriter.WriteFile(path, content, 0o644)
}
