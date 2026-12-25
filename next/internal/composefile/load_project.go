package composefile

import (
	"context"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/pkg/cnab"
)

// LoadProject merges the files and the override of a bundle before the variables
// are known, and returns the compose project. It returns an error if compose
// refuses the result.
//
// A value that uses a variable without a default, such as ${TAG}, is removed. The
// installer checks it later. A variable with a default, such as ${TAG:-latest},
// is replaced with this default. The image of a service and the content of a
// config are never removed. They keep the text of their variables.
//
// folder is the folder of the files, for their relative paths. If it is empty,
// LoadProject reads no other file from the disk. override may be nil.
func LoadProject(ctx context.Context, name, folder string, files []cnab.ComposeDocument, override *yaml.Node) (*types.Project, error) {
	documents := make([]cnab.ComposeDocument, len(files))
	for i, file := range files {
		fileNode, err := ParseMap(file.Config)
		if err != nil {
			return nil, err
		}
		documents[i].Name = file.Name
		if err := removeUnresolvedValues(fileNode, nil).Decode(&documents[i].Config); err != nil {
			return nil, err
		}
	}

	overrideText := ""
	if override != nil {
		data, err := yaml.Marshal(removeUnresolvedValues(override, nil))
		if err != nil {
			return nil, err
		}
		overrideText = string(data)
	}

	compose := cnab.Compose{Documents: documents}
	readsFiles := folder != ""
	return compose.Load(ctx, name, folder, types.Mapping{}, overrideText, readsFiles)
}

// removeUnresolvedValues returns a copy of a node without the values that use a
// variable without a default. It returns nil if the node itself is such a value.
// path has the keys that lead to the node. The items of a list have the path of
// the list.
func removeUnresolvedValues(node *yaml.Node, path []string) *yaml.Node {
	if node.Kind == yaml.MappingNode {
		return MapValues(node, func(key string, value *yaml.Node) *yaml.Node {
			return removeUnresolvedValues(value, append(slices.Clone(path), key))
		})
	}

	if node.Kind == yaml.SequenceNode {
		copiedNode := *node
		copiedNode.Content = nil
		for _, element := range node.Content {
			copiedElement := removeUnresolvedValues(element, path)
			if copiedElement != nil {
				copiedNode.Content = append(copiedNode.Content, copiedElement)
			}
		}
		return &copiedNode
	}

	isServiceImage := len(path) == 3 && path[0] == "services" && path[2] == "image"
	isConfigContent := len(path) == 3 && path[0] == "configs" && path[2] == "content"
	if isServiceImage || isConfigContent {
		// For compose, $$ is the character $, and not the start of a variable.
		copiedNode := *node
		copiedNode.Value = strings.ReplaceAll(node.Value, "$", "$$")
		return &copiedNode
	}

	variables := template.ExtractVariables(map[string]any{"value": node.Value}, template.DefaultPattern)
	for _, variable := range variables {
		if variable.DefaultValue == "" {
			return nil
		}
	}
	return node
}
