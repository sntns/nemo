package build

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// addParameterSources says which output of another bundle gives each parameter,
// in io.cnab.parameter-sources, which the bundle then requires.
func (b *bundleBuilder) addParameterSources(parameters map[string]parameter, dependencies *cnab.Dependencies) {
	parameterSources := cnab.ParameterSources{}
	for _, parameterName := range slices.Sorted(maps.Keys(parameters)) {
		place := MetadataKey + ".parameters." + parameterName
		source := parameters[parameterName].Source

		_, isDeclared := b.bundle.Parameters[parameterName]
		if !isDeclared || strings.HasPrefix(parameterName, reservedParameterPrefix) {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "no variable of the compose files has this parameter"))
			continue
		}
		if source.Dependency == "" || source.Output == "" {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place+".source", errdefs.ErrInvalid, "dependency and output are required"))
			continue
		}
		isRequired := false
		if dependencies != nil {
			_, isRequired = dependencies.Requires[source.Dependency]
		}
		if !isRequired {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place+".source.dependency", errdefs.ErrInvalid, "%s is not in dependencies.requires", source.Dependency))
			continue
		}

		sourceJSON, err := json.Marshal(map[string]string{
			"dependency": source.Dependency,
			"name":       source.Output,
		})
		if err != nil {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "%v", err))
			continue
		}
		parameterSources[parameterName] = cnab.ParameterSource{
			Priority: []string{cnab.SourceDependencyOutput},
			Sources:  map[string]json.RawMessage{cnab.SourceDependencyOutput: sourceJSON},
		}
	}

	if len(parameterSources) == 0 {
		return
	}
	b.bundle.RequiredExtensions = append(b.bundle.RequiredExtensions, cnab.ParameterSourcesExtension.Key)
	if err := cnab.ParameterSourcesExtension.Write(&b.bundle, parameterSources); err != nil {
		b.problems = append(b.problems, errdefs.NewErrorDiagnostic(MetadataKey+".parameters", errdefs.ErrInvalid, "%v", err))
	}
}
