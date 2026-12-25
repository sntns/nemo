package composefile_test

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/composefile"
)

// gill is given a file as it is written again: every text has to stay the same.
func TestParseKeepsEveryText(t *testing.T) {
	t.Run("each text in each style", func(t *testing.T) {
		texts := []string{
			"", " ", "\n", "\n\nfirst\n", "  indented\nfirst\n", "last  \n\n\n", "tab\tand\r\nwindows\r\n",
			"no end", "# no comment", "a: b", "- a", "yes", "0123", "1e3", "0x1F", "null", "~", "2026-12-24",
			"!reset x", "*alias", "&anchor", "%", "@", "`", "{{ .X }}", "é 🌊 \u2028 \u00a0", "\x01",
			strings.Repeat("long ", 100), "-----BEGIN KEY-----\nabc=\n-----END KEY-----\n", "---\nfoo", "'\"\\", "<<",
		}
		styles := []yaml.Style{
			0,
			yaml.DoubleQuotedStyle,
			yaml.LiteralStyle,
			yaml.FoldedStyle,
			yaml.SingleQuotedStyle,
		}
		for _, text := range texts {
			for _, style := range styles {
				file, err := yaml.Marshal(&yaml.Node{
					Kind: yaml.MappingNode,
					Content: []*yaml.Node{
						{Kind: yaml.ScalarNode, Value: "a"},
						{Kind: yaml.ScalarNode, Tag: "!!str", Value: text, Style: style},
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				// yaml writes some of them wrong.
				if err := yaml.Unmarshal(file, &map[string]any{}); err != nil {
					continue
				}
				checkWrittenAgain(t, file)
			}
		}
	})

	t.Run("a file of each kind of text", func(t *testing.T) {
		checkWrittenAgain(t, []byte("a: |2\n    two more\n  text\nb: >-\n  folded\n  text\n\n  more\nc: |+\n  kept\n\nd: \"\\x41\\u00e9\"\ne: 'it''s'\nf: plain on\n  two lines\ng: {x: , y: ~}\nh: 1_0\n"))
	})

	// OVERRIDES has the paths of files of one's own to check.
	for _, path := range strings.Fields(os.Getenv("OVERRIDES")) {
		t.Run(path, func(t *testing.T) {
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			checkWrittenAgain(t, file)
		})
	}
}

// checkWrittenAgain checks that a file has the same values once it was parsed and
// written again.
func checkWrittenAgain(t *testing.T, file []byte) {
	t.Helper()
	var valuesBefore map[string]any
	if err := yaml.Unmarshal(file, &valuesBefore); err != nil {
		t.Fatalf("%v:\n%s", err, file)
	}

	document, err := composefile.Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	writtenFile, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}

	var valuesAfter map[string]any
	if err := yaml.Unmarshal(writtenFile, &valuesAfter); err != nil {
		t.Fatalf("%v:\n%s", err, writtenFile)
	}
	for key := range valuesBefore {
		if !reflect.DeepEqual(valuesBefore[key], valuesAfter[key]) {
			t.Errorf("%q: expected %q, got %q", key, valuesBefore[key], valuesAfter[key])
		}
	}
	if len(valuesBefore) != len(valuesAfter) {
		t.Errorf("expected %d keys, got %d", len(valuesBefore), len(valuesAfter))
	}
}

func TestListFileReferenceAdvice(t *testing.T) {
	tests := []struct {
		name           string
		text           string
		expectedPlaces []string
	}{
		{
			name: "every place that names a file",
			text: `
include: [other.yaml]
configs: {rules: {file: rules.yaml}}
secrets: {key: {file: key.pem}}
services: {web: {env_file: .env, label_file: [labels], extends: {file: base.yaml, service: web}}}
`,
			expectedPlaces: []string{
				"configs.rules.file",
				"include",
				"secrets.key.file",
				"services.web.env_file",
				"services.web.extends.file",
				"services.web.label_file",
			},
		},
		{
			name: "values that name no file",
			text: `
include: []
configs: {rules: {file: !reset null}}
secrets: {key: {file: !reset null}}
services: {web: {env_file: [], label_file: , extends: {file: !reset null, service: base}}, worker: {extends: web}}
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			document, err := composefile.Parse([]byte(tc.text))
			if err != nil {
				t.Fatal(err)
			}
			adviceByPlace := composefile.ListFileReferenceAdvice(document, "copy its content")
			places := slices.Sorted(maps.Keys(adviceByPlace))
			if !slices.Equal(places, tc.expectedPlaces) {
				t.Errorf("expected the places %v, got %v", tc.expectedPlaces, places)
			}
			if len(places) > 0 && adviceByPlace["include"] != "copy its content" {
				t.Errorf("expected the given advice for include, got %q", adviceByPlace["include"])
			}
		})
	}
}
