//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/testutil/daemon"
	"github.com/sntns/nemo/pkg/target"
)

var downFromTargetCommand = regexp.MustCompile(`nemo down -f stack\.yaml --host \S+ --target \S+`)

const whoamiCompose = `x-nemo-bundle:
  name: whoami
  version: 1.0.0

services:
  whoami:
    image: traefik/whoami:v1.10
`

// The manifest gives a first Docker, then another one. nemo installs the stack there, and gives
// the command that removes it from the first.
func TestStackMovesToAnotherDocker(t *testing.T) {
	user := newPerson(t)
	if err := os.WriteFile(filepath.Join(user.folder, "compose.yaml"), []byte(whoamiCompose), 0o600); err != nil {
		t.Fatal(err)
	}
	firstDaemon, secondDaemon := user.startDaemon("first"), user.startDaemon("second")
	user.runScript(`nemo bundle build -f compose.yaml \
  --image traefik/whoami:v1.10=docker://traefik/whoami:v1.10 -o oci:build/whoami.oci`)

	user.writeStack("first", firstDaemon.Endpoint())
	user.runScript("nemo up -f stack.yaml")
	user.writeStack("second", secondDaemon.Endpoint())
	output := user.runScript("nemo up -f stack.yaml --progress plain 2>&1")

	const listContainers = "docker --tlsverify --tlscacert %[1]s/ca.pem --tlscert %[1]s/cert.pem --tlskey %[1]s/key.pem -H %[2]s ps -q --filter label=io.nemo.stack=hello"
	listFirst := fmt.Sprintf(listContainers, "first", firstDaemon.Endpoint().Host)
	listSecond := fmt.Sprintf(listContainers, "second", secondDaemon.Endpoint().Host)
	if user.runScript(listFirst) == "" || user.runScript(listSecond) == "" {
		t.Fatal("expected the stack on both Dockers")
	}
	command := downFromTargetCommand.FindString(output)
	if command == "" {
		t.Fatalf("expected the command to remove the stack from the first Docker, got:\n%s", output)
	}

	// --host uses the TLS files of the manifest, and each Docker of a test has its own.
	user.writeStack("first", secondDaemon.Endpoint())
	user.runScript(command)
	user.writeStack("second", secondDaemon.Endpoint())
	if containers := user.runScript(listFirst); containers != "" {
		t.Errorf("expected no container on the first Docker, got:\n%s", containers)
	}
	if user.runScript(listSecond) == "" {
		t.Error("expected the stack to stay on the second Docker")
	}
	output = user.runScript("nemo up -f stack.yaml --progress plain 2>&1")
	if strings.Contains(output, "also installed") {
		t.Errorf("expected no more warning, got:\n%s", output)
	}
}

// startDaemon starts a Docker, and writes the certificate of its client in a folder.
func (user *person) startDaemon(folderName string) *daemon.Daemon {
	user.t.Helper()
	startedDaemon, err := daemon.Start(user.t.Context(), daemon.Options{})
	if err != nil {
		user.t.Fatal(err)
	}
	user.t.Cleanup(func() {
		if err := startedDaemon.Stop(); err != nil {
			user.t.Error(err)
		}
	})
	folder := filepath.Join(user.folder, folderName)
	if err := os.Mkdir(folder, 0o700); err != nil {
		user.t.Fatal(err)
	}
	endpoint := startedDaemon.Endpoint()
	for fileName, content := range map[string][]byte{"ca.pem": endpoint.CA, "cert.pem": endpoint.Cert, "key.pem": endpoint.Key} {
		if err := os.WriteFile(filepath.Join(folder, fileName), content, 0o600); err != nil {
			user.t.Fatal(err)
		}
	}
	return startedDaemon
}

// writeStack writes the manifest of the stack for a Docker, with the TLS files of a folder.
func (user *person) writeStack(folderName string, endpoint target.Endpoint) {
	user.t.Helper()
	manifest := fmt.Sprintf(`schemaVersion: 1
name: hello
target:
  orchestrator: compose
  images: load
  host: %[1]s
  tls:
    ca:
      path: %[2]s/ca.pem
    cert:
      path: %[2]s/cert.pem
    key:
      path: %[2]s/key.pem
remote: oci:build/{{ .Component }}.oci
installations:
  - name: whoami
    bundle:
      version: 1.0.0
`, endpoint.Host, folderName)
	if err := os.WriteFile(filepath.Join(user.folder, "stack.yaml"), []byte(manifest), 0o600); err != nil {
		user.t.Fatal(err)
	}
}
