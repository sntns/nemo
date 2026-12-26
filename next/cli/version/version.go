// Package version has the version of nemo.
package version

import (
	"runtime/debug"
	"strings"
)

// stamped is the version of a release. It is set by the build of a release:
// -ldflags "-X github.com/sntns/nemo/next/cli/version.stamped=1.2.0".
var stamped string

// Version returns the version of the release, or that of the module if go install
// built it. Any other build is "dev".
func Version() string {
	if stamped != "" {
		return stamped
	}
	buildInfo, ok := debug.ReadBuildInfo()
	if !ok || buildInfo.Main.Version == "" || buildInfo.Main.Version == "(devel)" {
		return "dev"
	}
	return strings.TrimPrefix(buildInfo.Main.Version, "v")
}
