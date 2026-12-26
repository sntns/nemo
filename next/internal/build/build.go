// Package build builds a bundle from compose files: its bundle.json, which gill and any CNAB
// runtime read.
package build

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/composefile"
	"github.com/sntns/nemo/next/internal/decode"
	nemobundle "github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Request is what a bundle is built from.
type Request struct {
	// Files are compose files, merged in their order. One of them has
	// x-nemo-bundle.
	Files []string
	// Version is used instead of that of x-nemo-bundle.
	Version string
	// Images are the addresses of the images, by the name that a service gives
	// each.
	Images map[string]string
	// InstallerImage is the address of gill.
	InstallerImage string
}

// BuiltBundle is a bundle that is written nowhere yet.
type BuiltBundle struct {
	Name    string
	Version string
	JSON    []byte
	// Images are where its images are, as Push takes them.
	Images map[string]string
}

// ImageResolver finds an image at an address: that of bundle.Writer.
type ImageResolver func(ctx context.Context, address string) (nemobundle.ImageDescriptor, error)

// bundleBuilder has the bundle while it is built, and what is wrong with it.
type bundleBuilder struct {
	bundle         bundle.Bundle
	imageAddresses map[string]string
	problems       errdefs.Diagnostics
}

// Build builds the bundle: a parameter for each variable of the compose files, a
// credential for each secret that is read from a variable, the images by their
// digests, the compose files themselves, and what x-nemo-bundle says. It
// returns all that is wrong at once, unless compose cannot read them.
func Build(ctx context.Context, request Request, resolveImage ImageResolver) (BuiltBundle, error) {
	documents := make([]cnab.ComposeDocument, len(request.Files))
	var bundleMetadata metadata
	metadataFile := ""
	for i, file := range request.Files {
		data, err := os.ReadFile(file)
		if err != nil {
			return BuiltBundle{}, err
		}
		var config map[string]any
		if err := yaml.Unmarshal(data, &config); err != nil {
			return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: %w", file, err)
		}
		metadataBlock, hasMetadata := config[MetadataKey]
		if hasMetadata {
			if metadataFile != "" {
				return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s and %s both have %s, but only one file can have it", metadataFile, file, MetadataKey)
			}
			if err := decode.Strict(metadataBlock, &bundleMetadata); err != nil {
				return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: %s: %w", file, MetadataKey, err)
			}
			metadataFile = file
			delete(config, MetadataKey)
		}
		// compose ignores the version of a file, with a warning.
		delete(config, "version")
		documents[i] = cnab.ComposeDocument{Name: filepath.Base(file), Config: config}
	}
	if bundleMetadata.Name == "" {
		return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: %s.name is required", strings.Join(request.Files, ", "), MetadataKey)
	}

	builder := &bundleBuilder{
		bundle:         newBundle(bundleMetadata),
		imageAddresses: map[string]string{},
	}
	if request.Version != "" {
		builder.bundle.Version = request.Version
	}

	// compose reads the files that a document names: they are refused before.
	for _, document := range documents {
		documentNode, err := composefile.ParseMap(document.Config)
		if err != nil {
			return BuiltBundle{}, err
		}
		for place, advice := range composefile.ListFileReferenceAdvice(documentNode, "give each file with -f") {
			builder.problems = append(builder.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "not supported, because a bundle does not contain files: %s", advice))
		}
	}
	if len(builder.problems) > 0 {
		slices.SortStableFunc(builder.problems, func(a, b errdefs.Diagnostic) int {
			return strings.Compare(a.Subject, b.Subject)
		})
		return BuiltBundle{}, builder.problems
	}

	project, err := composefile.LoadProject(ctx, bundleMetadata.Name, filepath.Dir(request.Files[0]), documents, nil)
	if err != nil {
		return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	if builder.bundle.Version == "" {
		builder.problems = append(builder.problems, errdefs.NewErrorDiagnostic(MetadataKey+".version", errdefs.ErrInvalid, "required, unless the version is given with --version"))
	}
	builder.addParameters(documents, bundleMetadata.Outputs, project)
	builder.addCredentials(project)
	builder.addOutputs(bundleMetadata.Outputs)
	builder.addParameterSources(bundleMetadata.Parameters, bundleMetadata.Dependencies)
	builder.addExtensions(bundleMetadata.Dependencies, documents)
	builder.addServiceImages(ctx, project, request.Images, resolveImage)
	builder.addInstallerImage(ctx, request.InstallerImage, resolveImage)
	if len(builder.problems) > 0 {
		return BuiltBundle{}, builder.problems
	}

	checkedBundle, err := cnab.NewBundle(builder.bundle)
	if err != nil {
		return BuiltBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	bundleJSON, err := checkedBundle.Marshal()
	if err != nil {
		return BuiltBundle{}, err
	}
	return BuiltBundle{
		Name:    builder.bundle.Name,
		Version: builder.bundle.Version,
		JSON:    bundleJSON,
		Images:  builder.imageAddresses,
	}, nil
}
