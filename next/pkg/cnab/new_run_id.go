package cnab

import "github.com/cnabio/cnab-go/claim"

// NewRunID returns a new ID for a run. An ID sorts after those that were made
// before it.
func NewRunID() string {
	return claim.MustNewULID()
}
