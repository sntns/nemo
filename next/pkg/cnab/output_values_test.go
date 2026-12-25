package cnab_test

import "testing"

func TestRenderOutput(t *testing.T) {
	cnabBundle := newMinimalBundle()
	cnabBundle.Custom["io.nemo.outputs"] = map[string]any{
		"url":   map[string]any{"value": "https://${DOMAIN}:${PORT:-443}/$$"},
		"token": map[string]any{"value": "${TOKEN:?it is not given}"},
	}
	extendedBundle := mustNewBundle(t, cnabBundle)
	lookupVariable := func(variableName string) (string, bool) {
		if variableName == "DOMAIN" {
			return "example.com", true
		}
		return "", false
	}

	t.Run("variables replaced", func(t *testing.T) {
		text, err := extendedBundle.RenderOutput("url", lookupVariable)
		if err != nil {
			t.Fatal(err)
		}
		if text != "https://example.com:443/$" {
			t.Errorf("expected https://example.com:443/$, got %s", text)
		}
	})

	t.Run("required variable that has no value", func(t *testing.T) {
		_, err := extendedBundle.RenderOutput("token", lookupVariable)
		checkErrorContains(t, err, "output token: ")
	})

	t.Run("output that the bundle does not have", func(t *testing.T) {
		_, err := extendedBundle.RenderOutput("state", lookupVariable)
		checkErrorContains(t, err, "output state: the bundle has no such output")
	})

	t.Run("bundle without outputs", func(t *testing.T) {
		_, err := mustNewBundle(t, newMinimalBundle()).RenderOutput("url", lookupVariable)
		checkErrorContains(t, err, "output url: the bundle has no value for its outputs")
	})
}
