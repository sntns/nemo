//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var bashBlock = regexp.MustCompile("(?s)```bash\n(.*?)```")

// The commands are those of examples/README.md, which a reader copies.
func TestHelloExample(t *testing.T) {
	user := newPerson(t)
	if err := os.CopyFS(filepath.Join(user.folder, "examples"), os.DirFS("../../examples")); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("../../examples/README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := bashBlock.FindAllStringSubmatch(string(readme), -1)
	if len(blocks) != 2 {
		t.Fatalf("expected two blocks of commands in the README, got %d", len(blocks))
	}
	installScript, changeScript := blocks[0][1], "cd examples/hello\nexport HELLO_TOKEN=s3cret\n"+blocks[1][1]

	installOutput := user.runScript(installScript)
	for _, expected := range []string{"hello from nemo in eu5", "s3cret", "Hostname: "} {
		if !strings.Contains(installOutput, expected) {
			t.Errorf("expected %q, got:\n%s", expected, installOutput)
		}
	}

	changeOutput := user.runScript(changeScript)
	for _, expected := range []string{"hello from nemo in eu6", "nginx", "whoami"} {
		if !strings.Contains(changeOutput, expected) {
			t.Errorf("expected %q, got:\n%s", expected, changeOutput)
		}
	}
	leftObjects := user.runScript("docker ps -aq; docker volume ls -q; docker network ls -q --filter label=io.nemo.stack; docker images -q nginx; docker images -q traefik/whoami")
	if leftObjects != "" {
		t.Errorf("expected nothing left on the Docker, got:\n%s", leftObjects)
	}
}
