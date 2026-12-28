package cnab

import "testing"

func TestHasDeclaredName(t *testing.T) {
	compose := Compose{Documents: []ComposeDocument{
		{Config: map[string]any{"networks": map[string]any{"back": nil, "front": map[string]any{"name": "front"}}}},
		{Config: map[string]any{"networks": map[string]any{"back": map[string]any{"internal": true}}}},
	}}
	tests := []struct {
		name     string
		key      string
		override string
		expected bool
	}{
		{name: "the bundle gives none", key: "back", expected: false},
		{name: "the bundle gives one", key: "front", expected: true},
		{name: "a network that the bundle does not declare", key: "edge", expected: false},
		{name: "the override gives one", key: "back", override: "networks: {back: {name: b}}", expected: true},
		{name: "the override gives one by an alias", key: "back", override: "x-a: &a {name: b}\nnetworks: {back: {<<: *a}}", expected: true},
		{name: "the override gives another setting", key: "back", override: "networks: {back: {internal: false}}", expected: false},
		{name: "the override gives an empty one", key: "back", override: "networks: {back: {name: }}", expected: false},
		{name: "the override resets it", key: "back", override: "networks: {back: {name: !reset null}}", expected: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hasDeclaredName, err := compose.HasDeclaredName("networks", tc.key, tc.override)
			if err != nil {
				t.Fatal(err)
			}
			if hasDeclaredName != tc.expected {
				t.Errorf("expected %t, got %t", tc.expected, hasDeclaredName)
			}
		})
	}
}
