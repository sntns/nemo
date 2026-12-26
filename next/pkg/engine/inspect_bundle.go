package engine

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
)

// BundleInfo is the description of a bundle.
type BundleInfo struct {
	Name         string             `json:"name"`
	Version      string             `json:"version"`
	Description  string             `json:"description,omitempty"`
	Digest       string             `json:"digest,omitempty"`
	Parameters   []BundleValue      `json:"parameters,omitempty"`
	Credentials  []BundleValue      `json:"credentials,omitempty"`
	Outputs      []BundleValue      `json:"outputs,omitempty"`
	Actions      []BundleAction     `json:"actions,omitempty"`
	Dependencies []BundleDependency `json:"dependencies,omitempty"`
	Installer    string             `json:"installer"`
	Images       []BundleImage      `json:"images,omitempty"`
}

// BundleValue is a parameter, a credential or an output.
type BundleValue struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	// ApplyTo are the actions that take it or give it. It is empty for all the actions.
	ApplyTo []string `json:"applyTo,omitempty"`
	// Schema has its type, its default value and its constraints. It is nil for a
	// credential.
	Schema *definition.Schema `json:"schema,omitempty"`
}

// BundleAction is an action of a bundle other than install, upgrade and uninstall.
type BundleAction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Modifies    bool   `json:"modifies"`
	Stateless   bool   `json:"stateless"`
}

// BundleDependency is a bundle that another one requires.
type BundleDependency struct {
	Alias    string   `json:"alias"`
	Bundle   string   `json:"bundle"`
	Versions []string `json:"versions,omitempty"`
}

// BundleImage is an image that a bundle deploys, with its name in the bundle.
type BundleImage struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// InspectBundle returns the description of the bundle at an address, even if this nemo
// cannot run the bundle.
func (e *Engine) InspectBundle(ctx context.Context, address string) (_ *BundleInfo, err error) {
	defer sanitizeError(&err)
	pulledBundle, err := e.bundleSource.Pull(ctx, address, "")
	if err != nil {
		return nil, err
	}
	document, err := cnab.UnmarshalBundle(pulledBundle.JSON)
	if err != nil {
		return nil, err
	}
	inspectedBundle := load.Bundle{
		Document: document,
		Images:   pulledBundle.Images,
	}

	var parameters []BundleValue
	for _, parameterName := range slices.Sorted(maps.Keys(document.Parameters)) {
		if slices.Contains(contract.ReservedParameters, parameterName) {
			continue // only nemo sets it
		}
		parameter := document.Parameters[parameterName]
		schema := document.Definitions[parameter.Definition]
		parameters = append(parameters, BundleValue{
			Name:        parameterName,
			Description: parameter.Description,
			Required:    parameter.Required,
			Sensitive:   isWriteOnly(schema),
			ApplyTo:     parameter.ApplyTo,
			Schema:      schema,
		})
	}

	var credentials []BundleValue
	for _, credentialName := range slices.Sorted(maps.Keys(document.Credentials)) {
		if credentialName == contract.CredentialOverride {
			continue // only nemo sets it
		}
		credential := document.Credentials[credentialName]
		credentials = append(credentials, BundleValue{
			Name:        credentialName,
			Description: credential.Description,
			Required:    credential.Required,
			ApplyTo:     credential.ApplyTo,
		})
	}

	var outputs []BundleValue
	for _, outputName := range slices.Sorted(maps.Keys(document.Outputs)) {
		output := document.Outputs[outputName]
		schema := document.Definitions[output.Definition]
		outputs = append(outputs, BundleValue{
			Name:        outputName,
			Description: output.Description,
			Sensitive:   isWriteOnly(schema),
			ApplyTo:     output.ApplyTo,
			Schema:      schema,
		})
	}

	var actions []BundleAction
	for _, actionName := range slices.Sorted(maps.Keys(document.Actions)) {
		action := document.Actions[actionName]
		actions = append(actions, BundleAction{
			Name:        actionName,
			Description: action.Description,
			Modifies:    action.Modifies,
			Stateless:   action.Stateless,
		})
	}

	var dependencies []BundleDependency
	if document.Dependencies != nil {
		for _, requiredBundle := range document.Dependencies.ListBySequence() {
			dependency := BundleDependency{
				Alias:  requiredBundle.Name,
				Bundle: requiredBundle.Bundle,
			}
			if requiredBundle.Version != nil {
				dependency.Versions = requiredBundle.Version.Ranges
			}
			dependencies = append(dependencies, dependency)
		}
	}

	var images []BundleImage
	for _, imageKey := range slices.Sorted(maps.Keys(document.Images)) {
		declaredImage := document.Images[imageKey].Image
		images = append(images, BundleImage{
			Name:  imageKey,
			Image: cmp.Or(pulledBundle.Images[declaredImage], declaredImage),
		})
	}

	return sanitizeValue(&BundleInfo{
		Name:         document.Name,
		Version:      document.Version,
		Description:  document.Description,
		Digest:       pulledBundle.Digest,
		Parameters:   parameters,
		Credentials:  credentials,
		Outputs:      outputs,
		Actions:      actions,
		Dependencies: dependencies,
		Installer:    inspectedBundle.InstallerImage(),
		Images:       images,
	}), nil
}

// isWriteOnly returns true if a schema marks a secret, as CNAB says.
func isWriteOnly(schema *definition.Schema) bool {
	return schema != nil && schema.WriteOnly != nil && *schema.WriteOnly
}
