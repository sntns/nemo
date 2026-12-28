package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/next/pkg/manifest"
)

type parameterScreen struct {
	sourceField
	draft     *draft
	parameter declaredInput
}

func newParameterScreen(d *draft, parameterName string) *parameterScreen {
	parameter := d.findParameter(parameterName)
	valueKinds := []sourceKind{
		{key: literalKey, textLabel: "Value", placeholder: parameter.defaultValue, isHidden: parameter.isSecret || len(parameter.declaredBy) == 0},
		{key: host.SourcePath, textLabel: "File", placeholder: "/etc/shop/settings.json"},
		{key: host.SourceEnv, textLabel: "Variable", placeholder: "SHOP_DOMAIN"},
		{key: host.SourceCommand, textLabel: "Command", placeholder: "hostname -f"},
	}

	usedKind := ""
	text := ""
	value, isGiven := d.manifest.Parameters[parameterName]
	if isGiven {
		usedKind = literalKey
		text = value.Literal
	}
	if value.Source != nil {
		usedKind = value.Source.Key
		text = value.Source.Value
		isListed := slices.ContainsFunc(valueKinds, func(kind sourceKind) bool { return strings.EqualFold(kind.key, usedKind) })
		if !isListed {
			isHidden := strings.EqualFold(usedKind, host.SourceValue)
			valueKinds = append(valueKinds, sourceKind{key: usedKind, textLabel: "Text", isHidden: isHidden})
		}
	}

	valueKinds = append(valueKinds, sourceKind{key: noneKey})
	screen := &parameterScreen{
		sourceField: newSourceField("Kind", valueKinds, usedKind, text),
		draft:       d,
		parameter:   parameter,
	}
	screen.isTypingText = true
	return screen
}

func (s *parameterScreen) Title() string { return "Parameter " + s.parameter.name }

func (s *parameterScreen) Description() string {
	if len(s.parameter.declaredBy) == 0 && s.draft.areBundlesRead() {
		return "No bundle declares it, so nemo up refuses it. Choose none to remove it."
	}
	notes := []string{}
	if s.parameter.description != "" {
		notes = append(notes, strings.TrimSuffix(shortenText(s.parameter.description), ".")+".")
	}
	if len(s.parameter.declaredBy) > 0 {
		notes = append(notes, "For "+strings.Join(s.parameter.declaredBy, ", ")+".")
	}
	if len(s.parameter.givenBy) > 0 {
		notes = append(notes, "The manifest gives another value to "+strings.Join(s.parameter.givenBy, ", ")+".")
	}
	if len(s.parameter.missingFor) > 0 {
		notes = append(notes, "Required.")
	}
	if s.parameter.defaultValue != "" {
		notes = append(notes, "By default: "+s.parameter.defaultValue+".")
	}
	if s.parameter.schema != nil && len(s.parameter.schema.Enum) > 0 {
		notes = append(notes, "One of: "+strings.Join(formatAllowedValues(s.parameter.schema), ", ")+".")
	}
	return strings.Join(notes, " ")
}

// Save removes the parameter if the person chose none, or emptied its text: the bundle then
// uses its default.
func (s *parameterScreen) Save() error {
	if !s.isChanged() {
		return nil
	}
	_, isGiven := s.draft.manifest.Parameters[s.parameter.name]
	if err := s.checkText(isGiven); err != nil {
		return err
	}
	if s.kind().key == noneKey || s.text() == "" {
		delete(s.draft.manifest.Parameters, s.parameter.name)
		return nil
	}

	value := manifest.NewLiteralValue(s.text())
	if s.kind().key == literalKey {
		if err := checkLiteral(s.parameter.schema, s.text()); err != nil {
			return err
		}
	} else {
		source := newTypedSource(s.kind().key, s.text())
		value = manifest.NewSourceValue(source.Key, source.Value)
	}
	if s.draft.manifest.Parameters == nil {
		s.draft.manifest.Parameters = map[string]manifest.Value{}
	}
	s.draft.manifest.Parameters[s.parameter.name] = value
	return nil
}

// checkLiteral checks the type of a value, and that it is one of the allowed ones. nemo up
// checks the rest of the schema.
func checkLiteral(schema *definition.Schema, text string) error {
	if schema == nil {
		return nil
	}
	allowedValues := formatAllowedValues(schema)
	if len(allowedValues) > 0 && !slices.Contains(allowedValues, text) {
		return fmt.Errorf("expected one of: %s", strings.Join(allowedValues, ", "))
	}
	typeName, hasSingleType, _ := schema.GetType() //nolint:errcheck // no error but that it is not single
	if !hasSingleType {
		return nil
	}
	if _, err := schema.ConvertValue(text); err != nil {
		return fmt.Errorf("expected a value of type %s", typeName)
	}
	return nil
}

func formatAllowedValues(schema *definition.Schema) []string {
	var allowedValues []string
	for _, value := range schema.Enum {
		allowedValues = append(allowedValues, formatValue(value))
	}
	return allowedValues
}
