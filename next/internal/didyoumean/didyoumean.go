// Package didyoumean finds the name that a mistyped one was meant to be, as
// Terraform's package of that name.
package didyoumean

// maxEdits is how many edits away a suggestion may be.
const maxEdits = 2

// SuggestName returns the name that is the closest to the given one, or an empty
// text if none is close enough.
func SuggestName(givenName string, knownNames []string) string {
	closestName := ""
	// Replacing all its characters makes any name of a short one.
	fewestEdits := min(maxEdits+1, len(givenName))
	for _, knownName := range knownNames {
		edits := countEdits(givenName, knownName)
		if edits < fewestEdits {
			closestName = knownName
			fewestEdits = edits
		}
	}
	return closestName
}

// FormatSuggestion asks whether the closest name was meant. It returns an empty
// text if there is none.
func FormatSuggestion(givenName string, knownNames []string) string {
	suggestedName := SuggestName(givenName, knownNames)
	if suggestedName == "" {
		return ""
	}
	return "Did you mean " + suggestedName + "?"
}

// countEdits returns the Levenshtein distance between two names: how many
// characters to add, remove or replace to go from one to the other. It keeps one
// row of the usual matrix.
func countEdits(source, destination string) int {
	row := make([]int, len(destination)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(source) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(destination) {
			replaceEdits := diagonal
			if source[i] != destination[j] {
				replaceEdits++
			}
			removeEdits := row[j+1] + 1
			addEdits := row[j] + 1
			diagonal = row[j+1]
			row[j+1] = min(replaceEdits, removeEdits, addEdits)
		}
	}
	return row[len(destination)]
}
