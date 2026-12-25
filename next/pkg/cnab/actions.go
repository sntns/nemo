package cnab

import "github.com/cnabio/cnab-go/claim"

const (
	// ActionInstall is CNAB's action that installs a bundle.
	ActionInstall = claim.ActionInstall
	// ActionUpgrade is CNAB's action that changes what is installed.
	ActionUpgrade = claim.ActionUpgrade
	// ActionUninstall is CNAB's action that removes what is installed.
	ActionUninstall = claim.ActionUninstall
	// ActionValidate is a custom action of the bundles that nemo builds. It
	// checks the bundle against the target, and changes nothing.
	ActionValidate = "validate"
)
