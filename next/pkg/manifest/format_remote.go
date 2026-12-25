package manifest

import (
	"regexp"
	"strings"
	"text/template"
	"text/template/parse"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// remoteVariable matches a variable of Remote alone, such as {{.Component}}.
var remoteVariable = regexp.MustCompile(`^\{\{\.(\w+)\}\}$`)

// formatRemote returns the address that Remote gives to the bundle of an
// installation.
func (m *Manifest) formatRemote(installationName, bundleVersion string) (string, error) {
	remoteTemplate, err := template.New("remote").Option("missingkey=error").Parse(m.Remote)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	variables := map[string]string{
		"Component": installationName,
		"Version":   bundleVersion,
	}

	// Look for an unknown variable first, because the error of Execute for it is
	// written for a programmer.
	for _, node := range remoteTemplate.Root.Nodes {
		variable := remoteVariable.FindStringSubmatch(node.String())
		if node.Type() != parse.NodeAction || variable == nil {
			continue
		}
		if _, ok := variables[variable[1]]; !ok {
			return "", errdefs.Errorf(errdefs.ErrInvalid, "unknown variable %s: use {{.Component}} and {{.Version}}", node)
		}
	}

	var address strings.Builder
	if err := remoteTemplate.Execute(&address, variables); err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	return address.String(), nil
}
