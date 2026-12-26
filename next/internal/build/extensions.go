package build

import (
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// addExtensions adds what CNAB has no field for: that the installer needs
// Docker, the bundles that this one requires, and the compose files.
func (b *bundleBuilder) addExtensions(dependencies *cnab.Dependencies, documents []cnab.ComposeDocument) {
	b.bundle.RequiredExtensions = append(b.bundle.RequiredExtensions, cnab.DockerExtension.Key)
	if err := cnab.DockerExtension.Write(&b.bundle, cnab.Docker{}); err != nil {
		b.problems = append(b.problems, errdefs.NewErrorDiagnostic("", errdefs.ErrInvalid, "%v", err))
	}

	if dependencies != nil {
		if err := cnab.DependenciesExtension.Write(&b.bundle, *dependencies); err != nil {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(MetadataKey+".dependencies", errdefs.ErrInvalid, "%v", err))
		}
	}

	compose := cnab.Compose{
		SchemaVersion: cnab.ComposeSchemaVersion,
		Documents:     documents,
	}
	if err := cnab.ComposeExtension.Write(&b.bundle, compose); err != nil {
		b.problems = append(b.problems, errdefs.NewErrorDiagnostic("", errdefs.ErrInvalid, "%v", err))
	}
}
