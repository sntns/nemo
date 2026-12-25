package didyoumean_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/didyoumean"
)

func TestSuggestName(t *testing.T) {
	knownNames := []string{"replicas", "log-level", "log-file", "db"}
	for givenName, expectedName := range map[string]string{
		"replicsa":  "replicas",
		"log-levle": "log-level",
		"log-fil":   "log-file",
		"dn":        "db",
		"colour":    "",
		"ca":        "",
		"":          "",
		"LOG-LEVEL": "",
	} {
		suggestedName := didyoumean.SuggestName(givenName, knownNames)
		if suggestedName != expectedName {
			t.Errorf("%q: expected %q, got %q", givenName, expectedName, suggestedName)
		}
	}
}
