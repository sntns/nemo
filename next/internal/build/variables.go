package build

import (
	"strings"

	"github.com/compose-spec/compose-go/v2/template"
)

// variable is what the compose files say of a variable.
type variable struct {
	// defaultValues has each different default once.
	defaultValues map[string]bool
	isRequired    bool
}

// collectVariables adds to variables, by name, those of every text of a value.
// compose finds the variables of a whole document too, but keeps only one of
// their defaults, any of them.
func collectVariables(value any, variables map[string]*variable) {
	switch value := value.(type) {
	case map[string]any:
		for _, element := range value {
			collectVariables(element, variables)
		}
	case []any:
		for _, element := range value {
			collectVariables(element, variables)
		}
	case string:
		for _, part := range splitBeforeVariables(value) {
			extractedVariables := template.ExtractVariables(map[string]any{"": part}, template.DefaultPattern)
			for name, extractedVariable := range extractedVariables {
				if variables[name] == nil {
					variables[name] = &variable{defaultValues: map[string]bool{}}
				}
				if extractedVariable.Required {
					variables[name].isRequired = true
				}
				if extractedVariable.DefaultValue != "" {
					variables[name].defaultValues[extractedVariable.DefaultValue] = true
				}
			}
		}
	}
}

// splitBeforeVariables cuts a text before each variable that is not inside
// another one: compose gives only one of the defaults of a variable that a text
// has twice.
func splitBeforeVariables(text string) []string {
	var parts []string
	partStart := 0
	depth := 0
	for i := 0; i < len(text); i++ {
		switch {
		case strings.HasPrefix(text[i:], "$$"):
			i++
		case strings.HasPrefix(text[i:], "${"):
			if depth == 0 {
				parts = append(parts, text[partStart:i])
				partStart = i
			}
			depth++
			i++
		case text[i] == '}' && depth > 0:
			depth--
		}
	}
	return append(parts, text[partStart:])
}
