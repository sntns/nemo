package main

import (
	"strings"
	"testing"
)

func TestInstallationVersionOfBundleFile(t *testing.T) {
	tests := []struct {
		name    string
		command string
	}{
		{name: "upgrade", command: "upgrade"},
		{name: "install", command: "install"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			// The remote has an addon too: --version alone must not take it.
			env.pushBundle("docker://registry.example.com/shop/addon", "2.0.0", map[string]any{})
			addon := "  - {name: addon, bundle: {file: \"" + env.addonAddress() + "\"}}\n"
			env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML+addon))
			env.mustRun("up")
			manifestBefore := env.mustRun("stack", "inspect").stdout
			actionsBefore := strings.Join(env.modifyingActions(), "\n")

			env.mustFail("addon.oci", "installation", tc.command, "addon", "--version", "2.0.0")

			manifestAfter := env.mustRun("stack", "inspect").stdout
			if manifestAfter != manifestBefore {
				t.Errorf("expected the manifest unchanged, got:\n%s", manifestAfter)
			}
			actionsAfter := strings.Join(env.modifyingActions(), "\n")
			if actionsAfter != actionsBefore {
				t.Errorf("expected no installer to run, got:\n%s", actionsAfter)
			}

			// --bundle replaces the file.
			env.mustRun("installation", tc.command, "addon", "--bundle", "docker://registry.example.com/shop/addon", "--version", "2.0.0")
			assertContains(t, env.mustRun("stack", "inspect").stdout, "repository: registry.example.com/shop/addon")
		})
	}
}
