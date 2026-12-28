package bus

import (
	"slices"
	"strings"
)

// newSecretMasker returns a replacer that writes the mask instead of each of these forms of
// the secrets.
func newSecretMasker(secretForms []string) *strings.Replacer {
	// The longest are masked first. Otherwise, a secret that is the start of
	// another one would leave the end of the other one in the text.
	sortedForms := slices.SortedFunc(slices.Values(secretForms), func(left, right string) int {
		return len(right) - len(left)
	})

	var replacements []string
	for _, secretForm := range sortedForms {
		// Nothing is left of a secret that is an escape sequence, once it is sanitized.
		if secretForm != "" {
			replacements = append(replacements, secretForm, secretMask)
		}
	}
	return strings.NewReplacer(replacements...)
}
