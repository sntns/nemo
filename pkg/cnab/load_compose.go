package cnab

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
)

// Load merges the documents, then the override if there is one, and returns the
// compose project. Its relative paths start from workingDirectory. ${VARIABLE}
// is replaced with the variables.
//
// A document may name files: env_file, label_file, include, extends. They are on
// the machine where the installer runs. If readsFiles is false, Load is called on
// another machine: it leaves these files out, and returns an error for extends.
func (compose Compose) Load(ctx context.Context, projectName, workingDirectory string, variables types.Mapping, override string, readsFiles bool) (*types.Project, error) {
	var configFiles []types.ConfigFile
	for i, document := range compose.Documents {
		// The loader changes the maps that it is given, so it is given a copy.
		documentJSON, err := json.Marshal(document.Config)
		if err != nil {
			return nil, err
		}
		var config map[string]any
		if err := json.Unmarshal(documentJSON, &config); err != nil {
			return nil, err
		}
		convertWholeNumbers(config)

		fileName := document.Name
		if fileName == "" {
			fileName = fmt.Sprintf("compose-%d.yaml", i)
		}
		configFiles = append(configFiles, types.ConfigFile{
			Filename: fileName,
			Config:   config,
		})
	}
	if strings.TrimSpace(override) != "" {
		// The loader reads the tags !reset and !override in a text only.
		configFiles = append(configFiles, types.ConfigFile{
			Filename: "override.yaml",
			Content:  []byte(override),
		})
	}

	configDetails := types.ConfigDetails{
		WorkingDir:  workingDirectory,
		ConfigFiles: configFiles,
		Environment: variables,
	}
	return loader.LoadWithContext(ctx, configDetails, func(options *loader.Options) {
		options.SetProjectName(projectName, true)
		if !readsFiles {
			// The loader prints a warning for a variable that has no value. The installer
			// prints it when it runs.
			options.Interpolate.Substitute = func(text string, mapping template.Mapping) (string, error) {
				return template.SubstituteWithOptions(text, mapping, template.WithoutLogging)
			}
			options.SkipInclude = true
			options.SkipResolveEnvironment = true
			options.SkipResolveLabels = true
			// The first loader that accepts a file loads it.
			options.ResourceLoaders = append([]loader.ResourceLoader{refusingFileLoader{}}, options.ResourceLoaders...)
		}
	})
}

// convertWholeNumbers changes each float64 without a fraction into an int. Every
// number of a JSON document is a float64, but the compose loader expects an int
// for a port, a file mode or a ulimit: it returns an error, or panics.
func convertWholeNumbers(node any) any {
	switch node := node.(type) {
	case map[string]any:
		for key, child := range node {
			node[key] = convertWholeNumbers(child)
		}
	case []any:
		for i, child := range node {
			node[i] = convertWholeNumbers(child)
		}
	case float64:
		// Above 1<<53, a float64 may not be the number that was written.
		if node == math.Trunc(node) && math.Abs(node) <= 1<<53 {
			return int(node)
		}
	}
	return node
}

// refusingFileLoader refuses the file that a service extends.
type refusingFileLoader struct{}

func (refusingFileLoader) Accept(string) bool {
	return true
}

func (refusingFileLoader) Load(_ context.Context, path string) (string, error) {
	return "", fmt.Errorf("the file %s cannot be read, because a bundle does not contain files", path)
}

func (refusingFileLoader) Dir(path string) string {
	return filepath.Dir(path)
}
