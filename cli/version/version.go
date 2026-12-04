// Package version is nemo's version.
package version

import (
	"runtime/debug"
	"strings"
)

// stamped is the version a release stamps: -X github.com/sntns/nemo/cli/version.stamped=1.2.0.
var stamped string

// Version is nemo's version: the release's, else the module's as go install
// stamps it.
func Version() string {
	if stamped != "" {
		return stamped
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
