package main

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
)

func TestCompletion(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", env.writeFile("blog.yaml", "schemaVersion: 1\nname: blog\ntarget: {orchestrator: swarm}\ninstallations: []\n"))
	env.mustRun("stack", "import", shopFile)
	env.mustRun("up")
	// It is uninstalled, and still in the manifest.
	env.mustRun("down", "web")
	// It only has portal, and the records also have api and database.
	portalFile := env.writeFile("portal.yaml", strings.Split(shopYAML, "  - name: database")[0]+"  - name: portal\n    bundle: {version: 1.4.0}\n")

	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{name: "stack", args: []string{"stack", "use", ""}, expected: []string{"blog", "shop"}},
		{name: "after the stack", args: []string{"stack", "use", "blog", ""}},
		{name: "--stack", args: []string{"up", "--stack", ""}, expected: []string{"blog", "shop"}},
		{name: "installations of the manifest", args: []string{"up", ""}, expected: []string{"api", "database", "web"}},
		{name: "installations not given yet", args: []string{"up", "api", ""}, expected: []string{"database", "web"}},
		{name: "installations of a file", args: []string{"down", "-f", portalFile, ""}, expected: []string{"api", "database", "portal"}},
		{name: "up of a file", args: []string{"up", "-f", portalFile, ""}, expected: []string{"portal"}},
		{name: "down of the others", args: []string{"down", "api", "database", ""}, expected: []string{"web"}},
		{name: "logs of the others", args: []string{"logs", "nginx", ""}, expected: []string{"api", "postgres"}},
		{name: "installations of another stack", args: []string{"up", "--stack", "blog", ""}},
		{name: "one installation", args: []string{"installation", "inspect", ""}, expected: []string{"api", "database", "web"}},
		{name: "after the installation", args: []string{"installation", "inspect", "api", ""}},
		{name: "outputs", args: []string{"installation", "outputs", "database", ""}, expected: []string{"url"}},
		{name: "services", args: []string{"logs", ""}, expected: []string{"api", "nginx", "postgres"}},
		{name: "services of an installation", args: []string{"logs", "--installation", "web", ""}, expected: []string{"nginx"}},
		{name: "--installation", args: []string{"logs", "--installation", ""}, expected: []string{"api", "database", "web"}},
		{name: "--orchestrator", args: []string{"installation", "install", "cache", "--orchestrator", ""}, expected: []string{"compose", "kubernetes", "swarm"}},
		{name: "stack of unlock", args: []string{"stack", "unlock", ""}, expected: []string{"blog", "shop"}},
		{name: "lock of a file", args: []string{"stack", "unlock", "-f", shopFile, ""}},
		{name: "unknown stack", args: []string{"up", "--stack", "nothing", ""}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout := env.mustRun(append([]string{"__complete"}, tc.args...)...).stdout
			suggestions := []string{}
			for line := range strings.Lines(stdout) {
				if !strings.HasPrefix(line, ":") {
					suggestions = append(suggestions, strings.TrimSpace(line))
				}
			}
			if strings.Join(suggestions, " ") != strings.Join(tc.expected, " ") {
				t.Errorf("expected %q, got %q", tc.expected, suggestions)
			}
			// 4 tells the shell not to suggest files.
			assertContains(t, stdout, ":4\n")
		})
	}
}

func TestCompletionOfOutputs(t *testing.T) {
	env := newTestEnv(t)
	env.installVault()
	stackFile := env.writeFile("shop.yaml", vaultYAML+"  - name: database\n    bundle: {repository: registry.example.com/shop/database, version: 16.2.0}\n")
	env.mustRun("up", "-f", stackFile)
	env.handleVault(driver.Exit{Outputs: map[string][]byte{"receipt": []byte("sealed"), "key": []byte("k3y")}})
	env.mustRun("installation", "invoke", "vault", "seal", "-f", stackFile)

	database := env.mustRun("__complete", "installation", "outputs", "-f", stackFile, "database", "").stdout
	if database != "url\n:4\n" {
		t.Errorf("expected the output of database, got %q", database)
	}
	vault := env.mustRun("__complete", "installation", "outputs", "-f", stackFile, "vault", "").stdout
	if vault != "key\nreceipt\n:4\n" {
		t.Errorf("expected the outputs of vault, got %q", vault)
	}
}

// Completing must never wait for a target that does not answer, nor print an error.
func TestCompletionWithoutTarget(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.targetError = errUnreachable
	result := env.mustRun("__complete", "logs", "")
	if !strings.HasPrefix(result.stdout, ":4\n") || strings.Contains(result.stderr, "Docker daemon") {
		t.Errorf("expected no suggestion and no error, got %q and %q", result.stdout, result.stderr)
	}
}
