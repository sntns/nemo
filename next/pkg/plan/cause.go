package plan

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CauseCode is a reason for a node to act. The values are in the saved plans, so
// they do not change.
type CauseCode string

// The line above each code tells what the cause has in Subject, From and To. A
// code without such a line leaves them empty.
const (
	// The installation is not installed yet.
	CauseNew CauseCode = "new"
	// The policy is PolicyConverge, and there is no other cause.
	CauseConverge CauseCode = "converge"
	// From and To are the versions of the bundle, or its digests if the version
	// is the same.
	CauseBundleChanged CauseCode = "bundle changed"
	// Subject is the parameter. From and To are its values, and both are empty
	// for a secret.
	CauseParameterChanged CauseCode = "parameter changed"
	// Subject is the credential.
	CauseCredentialChanged CauseCode = "credential changed"
	// Subject is the alias of the dependency in the bundle. From and To are the
	// installations that provide it.
	CauseDependencyChanged CauseCode = "dependency changed"
	CauseOverrideChanged   CauseCode = "override changed"
	// The stack moves to another target. From and To are the two targets.
	CauseTargetChanged CauseCode = "target changed"
	// Subject is the action of the last run, and To is its status.
	CauseLastRunFailed CauseCode = "last run failed"
	// To is the result of the status action of the bundle.
	CauseStatusDrifted CauseCode = "status drifted"
	// Subject is the name of the manifest for a message, such as shop.yaml. From
	// is the repository and the version of the installed bundle.
	CauseRemovedFromManifest CauseCode = "removed from manifest"
	// Subject is the installation, which the manifest now declares as external.
	CauseBecameExternal CauseCode = "became external"
	CauseForceRecreate  CauseCode = "force recreate"
	// The command asks for the removal, as a down does.
	CauseRequested CauseCode = "requested"
	// The target does not have the network, the volume or the image.
	CauseMissing CauseCode = "missing"
	// The bundles declare the network differently from the one on the target.
	CauseDeclarationChanged CauseCode = "declaration changed"
	// No installation uses the network any more.
	CauseUnused CauseCode = "unused"
	// Subject is a parameter whose value is an output of another node, so it is
	// only known during the apply.
	CauseKnownAfterApply CauseCode = "known after apply"
	// Subject is a network or a volume that was created again since the last run,
	// such as "network shop_default".
	CauseObjectChanged CauseCode = "object changed"
)

// Cause is a reason for a node to act. CauseCode tells what Subject, From and To
// are.
type Cause struct {
	Code    CauseCode `json:"code"`
	Subject string    `json:"subject,omitempty"`
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
}

// maxValueLength is the number of characters of the longest value that is
// printed.
const maxValueLength = 40

// String returns the text of the cause for the user.
func (c Cause) String() string {
	switch c.Code {
	case CauseBundleChanged:
		return fmt.Sprintf("bundle %s → %s", c.From, c.To)
	case CauseParameterChanged:
		hasNoValue := c.From == "" && c.To == ""
		if hasNoValue || !isShortText(c.From) || !isShortText(c.To) {
			return fmt.Sprintf("parameter %s changed", c.Subject)
		}
		return fmt.Sprintf("parameter %s: %s → %s", c.Subject, cmp.Or(c.From, "none"), cmp.Or(c.To, "none"))
	case CauseCredentialChanged:
		return fmt.Sprintf("credential %s changed", c.Subject)
	case CauseDependencyChanged:
		return fmt.Sprintf("dependency %s %s → %s", c.Subject, c.From, c.To)
	case CauseLastRunFailed:
		return fmt.Sprintf("last %s %s", c.Subject, c.To)
	case CauseStatusDrifted:
		return fmt.Sprintf("bundle status: %s", c.To)
	case CauseRemovedFromManifest:
		return fmt.Sprintf("removed from %s (installed bundle: %s)", c.Subject, c.From)
	case CauseBecameExternal:
		return fmt.Sprintf("%s became external", c.Subject)
	case CauseKnownAfterApply:
		return fmt.Sprintf("parameter %s known after apply", c.Subject)
	case CauseTargetChanged:
		return "target changed"
	case CauseConverge:
		return "runs at every up"
	case CauseObjectChanged:
		return fmt.Sprintf("%s changed", c.Subject)
	}
	return string(c.Code)
}

// isShortText reports whether a value can be printed on the same line as another
// one.
func isShortText(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxValueLength {
		return false
	}
	return !strings.ContainsFunc(value, unicode.IsControl)
}

// DescribeAction returns the text that the plan prints after the action of a
// node. It has the causes of the action, except those that the action already
// tells: an install of a new installation, or a removal that the command asked
// for. A parameter that is known after apply is only printed if the node has no
// other cause. The removal of a volume has a warning instead: "with its data".
func (n Node) DescribeAction() string {
	if n.Kind == KindVolume && n.Action == ActionRemove {
		return "with its data"
	}
	hasOtherCause := slices.ContainsFunc(n.Causes, func(cause Cause) bool {
		return cause.Code != CauseKnownAfterApply
	})
	var descriptions []string
	for _, cause := range n.Causes {
		switch cause.Code {
		case CauseNew, CauseMissing, CauseRequested, CauseConverge:
			continue
		case CauseKnownAfterApply:
			if hasOtherCause {
				continue
			}
		}
		descriptions = append(descriptions, cause.String())
	}
	return strings.Join(descriptions, "; ")
}
