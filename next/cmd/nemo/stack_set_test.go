package main

import (
	"path/filepath"
	"testing"
)

func TestStackSet(t *testing.T) {
	env := newTestEnv(t)
	env.mustFail("no current stack", "stack", "set", "--param", "region=eu6")
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))

	env.mustFail("nothing to change: give --remote, --param or --credential", "stack", "set")
	result := env.mustRun("stack", "set", "--param", "region=eu6", "--param", "size=large", "--credential", "tls-key=env:NEW_TLS_KEY", "--credential", "token=env:TOKEN")
	assertContains(t, result.stderr, "Changed the manifest of stack shop. To apply it, run nemo up")
	savedManifest := env.mustRun("stack", "inspect").stdout
	assertContains(t, savedManifest, "region: eu6", "size: large", "NEW_TLS_KEY", "env: TOKEN")
	assertNotContains(t, savedManifest, "SHOP_TLS_KEY")

	// The other parameters stay, and the stack is the one that is named.
	env.mustRun("stack", "import", env.writeFile("blog.yaml", "schemaVersion: 1\nname: blog\ntarget: {orchestrator: swarm}\ninstallations: []\n"))
	result = env.mustRun("stack", "set", "shop", "--param", "region=eu7", "--remote", "docker://mirror.example.com/{{.Component}}:{{.Version}}")
	assertContains(t, result.stderr, "run nemo up --stack shop")
	savedManifest = env.mustRun("stack", "inspect", "shop").stdout
	assertContains(t, savedManifest, "region: eu7", "size: large", "docker://mirror.example.com/")

	// The next up runs from any folder.
	env.mustRun("stack", "set", "shop", "--remote", "oci:build/{{.Component}}.oci")
	workingDirectory, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, env.mustRun("stack", "inspect", "shop").stdout, "oci:"+filepath.Join(workingDirectory, "build", "{{"))
	env.mustRun("stack", "set", "shop", "--remote", "./build/{{.Component}}/bundle.json")
	assertContains(t, env.mustRun("stack", "inspect", "shop").stdout, "remote: "+filepath.Join(workingDirectory, "build", "{{"))
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML), "--remote", "other/{{.Component}}/bundle.json")
	assertContains(t, env.mustRun("stack", "inspect", "shop").stdout, "remote: "+filepath.Join(workingDirectory, "other", "{{"))

	env.mustFail("remote", "stack", "set", "shop", "--remote", "docker://mirror.example.com/{{.Nothing}}")
	assertContains(t, env.mustRun("stack", "inspect", "shop").stdout, "remote: "+filepath.Join(workingDirectory, "other", "{{"))
	env.mustFail("stack cache not found", "stack", "set", "cache", "--param", "a=b")
}

func TestStackInspectJSON(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	assertContains(t, env.mustRun("stack", "inspect", "--format", "json").stdout, `"name": "shop"`, `"orchestrator": "swarm"`)
	assertContains(t, env.mustFail("stack cache not found", "stack", "inspect", "cache", "--format", "json").stdout, `"error": "stack cache not found`)
}
