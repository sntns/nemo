package command

import "github.com/sntns/nemo/next/pkg/target"

const shortIDLength = 12

// FormatTarget returns the short form of a target, which --target accepts.
func FormatTarget(identity target.Identity) string {
	if identity.IsZero() {
		return EmptyCell
	}
	id := identity.ID
	if len(id) > shortIDLength {
		id = id[:shortIDLength]
	}
	return identity.Kind + ":" + id
}
