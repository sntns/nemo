package planner

import (
	"fmt"

	"github.com/sntns/nemo/next/pkg/records"
)

// InstallerSupport says which installers a target takes, of those that need
// something of it. The installer of any other bundle needs nothing.
type InstallerSupport struct {
	// BuiltByNemo is for the bundles that nemo built.
	BuiltByNemo bool
	// Docker is for the installers that drive a Docker.
	Docker bool
}

// CheckInstallerSupport returns why the installer of a bundle cannot run on a
// target. The reason is empty if it can.
func CheckInstallerSupport(isBuiltByNemo, isDockerRequired bool, targetID records.TargetID, installerSupport InstallerSupport) (reason, detail string) {
	if isBuiltByNemo && !installerSupport.BuiltByNemo {
		return fmt.Sprintf("the bundle was built by nemo, and the installer of nemo cannot deploy to a %s target yet", targetID.Kind), "Use a CNAB bundle that has its own installer for this target."
	}
	if isDockerRequired && !installerSupport.Docker {
		return fmt.Sprintf("the bundle requires io.cnab.docker, but a %s target has no Docker", targetID.Kind), ""
	}
	return "", ""
}
