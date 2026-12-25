package target

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	validation "github.com/go-ozzo/ozzo-validation/v4"
)

// VolumeDriver is a volume driver and its options.
type VolumeDriver struct {
	Driver  string            `json:"driver,omitempty"`
	Options map[string]string `json:"options,omitempty"`
}

// VolumeType is what a target makes the volumes of a type with. A bundle gives a
// type to a volume with x-nemo-volume.
//
// The driver, the options and the directory to create are templates. They have
// {{.Stack}}, {{.Name}}, the name of the volume in its bundle, and {{.Options}},
// the options that its x-nemo-volume gives. {{AppendJoin .Options ","}} adds
// these to a list.
type VolumeType struct {
	VolumeDriver
	// Provision is the directory to create before each volume. Some drivers need
	// it, because they mount a directory of a storage that must exist.
	Provision *VolumeProvision `json:"provision,omitempty"`
}

// VolumeProvision is a directory to create in a storage. Volume mounts the
// storage.
type VolumeProvision struct {
	Directory string       `json:"directory"`
	Volume    VolumeDriver `json:"volume"`
}

// Validate checks the directory to create, if there is one.
func (volumeType VolumeType) Validate() error {
	return validation.ValidateStruct(&volumeType, validation.Field(&volumeType.Provision))
}

// Validate checks that the directory is not empty.
func (provision VolumeProvision) Validate() error {
	return validation.ValidateStruct(&provision, validation.Field(&provision.Directory, validation.Required))
}

// Render executes the templates of the type for one volume.
func (volumeType VolumeType) Render(stack, name string, options []string) (VolumeType, error) {
	templateData := map[string]any{
		"Stack":   stack,
		"Name":    name,
		"Options": options,
	}
	renderedType := VolumeType{}

	driver, err := renderTemplate(volumeType.Driver, templateData)
	if err != nil {
		return VolumeType{}, fmt.Errorf("driver: %w", err)
	}
	renderedType.Driver = driver

	if len(volumeType.Options) > 0 {
		renderedType.Options = map[string]string{}
	}
	for _, optionName := range slices.Sorted(maps.Keys(volumeType.Options)) {
		optionValue, err := renderTemplate(volumeType.Options[optionName], templateData)
		if err != nil {
			return VolumeType{}, fmt.Errorf("options.%s: %w", optionName, err)
		}
		renderedType.Options[optionName] = optionValue
	}

	if volumeType.Provision != nil {
		directory, err := renderTemplate(volumeType.Provision.Directory, templateData)
		if err != nil {
			return VolumeType{}, fmt.Errorf("provision.directory: %w", err)
		}
		renderedType.Provision = &VolumeProvision{
			Directory: directory,
			Volume:    volumeType.Provision.Volume,
		}
	}
	return renderedType, nil
}

// renderTemplate executes one template. A key that templateData does not have is
// an error.
func renderTemplate(text string, templateData map[string]any) (string, error) {
	functions := template.FuncMap{"AppendJoin": appendJoin}
	parsedTemplate, err := template.New("").Option("missingkey=error").Funcs(functions).Parse(text)
	if err != nil {
		return "", err
	}
	var renderedText bytes.Buffer
	if err := parsedTemplate.Execute(&renderedText, templateData); err != nil {
		return "", err
	}
	return renderedText.String(), nil
}

// appendJoin puts the separator before each element, and not only between them:
// the result goes at the end of a list that already has an element.
func appendJoin(elements []string, separator string) string {
	var joinedElements strings.Builder
	for _, element := range elements {
		joinedElements.WriteString(separator + element)
	}
	return joinedElements.String()
}
