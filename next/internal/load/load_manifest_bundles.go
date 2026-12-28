package load

import (
	"context"
	"slices"
	"sync"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// ManifestBundles are the bundles of the manifest, for the installations that a command
// names.
type ManifestBundles struct {
	Bundles map[string]RenderedBundle
	// Installations are those of Bundles whose dependencies are all bound to an
	// installation. Problems says why the others are not.
	Installations map[string]Installation
	Problems      errdefs.Diagnostics
}

// LoadManifestBundles reads the bundles that the manifest lists, all at once, and
// binds their dependencies. Without names, it reads those of all the installations.
// A bundle that cannot be read is a problem of its installation, and the others
// are read.
func (l BundleLoader) LoadManifestBundles(ctx context.Context, installationNames []string) ManifestBundles {
	manifestBundles := ManifestBundles{
		Bundles:       map[string]RenderedBundle{},
		Installations: map[string]Installation{},
	}

	var mutex sync.Mutex
	var waitGroup sync.WaitGroup
	loadErrors := make([]error, len(l.Manifest.Installations))
	for i, installation := range l.Manifest.Installations {
		if installation.External != nil {
			continue
		}
		if len(installationNames) > 0 && !slices.Contains(installationNames, installation.Name) {
			continue
		}
		waitGroup.Go(func() {
			renderedBundle, err := l.loadManifestBundle(ctx, installation)
			if err != nil {
				loadErrors[i] = err
				return
			}
			mutex.Lock()
			defer mutex.Unlock()
			manifestBundles.Bundles[installation.Name] = renderedBundle
		})
	}
	waitGroup.Wait()

	// The problems are in the order of the manifest.
	for i, installation := range l.Manifest.Installations {
		err := loadErrors[i]
		if err != nil {
			manifestBundles.Problems = append(manifestBundles.Problems, errdefs.NewErrorDiagnostic(installation.Name, err, "%v", err))
		}
	}

	boundDependencies, problems := BindDependencies(l.Manifest, manifestBundles.Bundles)
	manifestBundles.Problems = append(manifestBundles.Problems, problems...)
	for installationName, dependencies := range boundDependencies {
		manifestBundles.Installations[installationName] = Installation{
			ManifestInstallation: l.CallerInputs.MergeIntoInstallation(l.Manifest, installationName),
			Bundle:               manifestBundles.Bundles[installationName],
			Dependencies:         dependencies,
		}
	}
	return manifestBundles
}

// loadManifestBundle reads the bundle of one installation, adds its override, and finds what
// it deploys.
func (l BundleLoader) loadManifestBundle(ctx context.Context, installation manifest.Installation) (RenderedBundle, error) {
	bundle, err := l.LoadBundle(ctx, installation)
	if err != nil {
		return RenderedBundle{}, err
	}
	overriddenBundle, err := bundle.addOverride(installation.Override)
	if err != nil {
		return RenderedBundle{}, err
	}
	if err := overriddenBundle.checkOverride(ctx, l.Manifest.Name); err != nil {
		return RenderedBundle{}, err
	}

	parameters := l.CallerInputs.MergeIntoInstallation(l.Manifest, installation.Name).Parameters
	resources, err := l.Renderer.Render(RenderRequest{
		StackName:   l.Manifest.Name,
		Bundle:      overriddenBundle,
		Networks:    l.Manifest.Networks,
		Volumes:     l.Manifest.Volumes,
		VolumeTypes: l.Manifest.Target.Volumes,
		LookupVariable: func(variable string) (string, bool) {
			return overriddenBundle.lookupManifestVariable(parameters, variable)
		},
	})
	if err != nil {
		return RenderedBundle{}, err
	}
	if len(resources.UnresolvedVariables) > 0 {
		return RenderedBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "variable %s is used in the declaration of a network or a volume of the stack: write the value of its parameter as text in the manifest, not with a source such as {env: NAME} or {path: FILE}", resources.UnresolvedVariables[0])
	}
	return RenderedBundle{Bundle: overriddenBundle, BundleResources: resources}, nil
}

// lookupManifestVariable returns the value of a variable of the compose document:
// that of its parameter in the manifest, or else the default of the bundle. It
// returns false for a value that is read only when the installer starts. A
// variable that has no parameter is empty, as for docker compose.
func (b Bundle) lookupManifestVariable(parameters map[string]manifest.Value, variable string) (string, bool) {
	for parameterName, parameter := range b.Document.Parameters {
		if parameter.Destination == nil || parameter.Destination.EnvironmentVariable != variable {
			continue
		}
		value, isGiven := parameters[parameterName]
		if isGiven {
			return value.Literal, value.Source == nil
		}
		if b.Document.ParameterSources != nil {
			parameterSource := (*b.Document.ParameterSources)[parameterName]
			if len(parameterSource.Sources) > 0 {
				return "", false
			}
		}
		defaultText, err := cnab.FormatParameterValue(parameterName, b.Document.Definitions[parameter.Definition].Default)
		return defaultText, err == nil
	}
	return "", true
}
