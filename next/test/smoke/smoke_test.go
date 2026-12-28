// Package smoke runs the program nemo on each system that it is released for, without a
// Docker. NEMO_TEST_BINARY is the program of an archive of a release; without it, the tests
// build nemo.
package smoke

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/random"
)

var nemoProgram string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	nemoProgram = os.Getenv("NEMO_TEST_BINARY")
	if nemoProgram != "" {
		return m.Run()
	}
	folder, err := os.MkdirTemp("", "nemo-smoke")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(folder) }()
	nemoProgram = filepath.Join(folder, "nemo")
	if runtime.GOOS == "windows" {
		nemoProgram += ".exe"
	}
	buildOutput, err := exec.Command("go", "build", "-o", nemoProgram, "github.com/sntns/nemo/next/cmd/nemo").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "building nemo: %v: %s\n", err, buildOutput)
		return 1
	}
	return m.Run()
}

// testEnv is a folder where a person works, whose name has what a shell or a URL would read
// otherwise.
type testEnv struct {
	t      *testing.T
	folder string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := &testEnv{
		t:      t,
		folder: filepath.Join(t.TempDir(), "My Stacks é"),
	}
	if err := os.Mkdir(env.folder, 0o700); err != nil {
		t.Fatal(err)
	}
	return env
}

func (env *testEnv) writeFile(name, content string) {
	env.t.Helper()
	if err := os.WriteFile(filepath.Join(env.folder, name), []byte(content), 0o600); err != nil {
		env.t.Fatal(err)
	}
}

// writeImage writes an image in a layout, as docker buildx build --output type=oci does.
func (env *testEnv) writeImage(name string) {
	env.t.Helper()
	image, err := random.Image(64, 2)
	if err != nil {
		env.t.Fatal(err)
	}
	layoutPath, err := layout.Write(filepath.Join(env.folder, name), empty.Index)
	if err != nil {
		env.t.Fatal(err)
	}
	if err := layoutPath.AppendImage(image); err != nil {
		env.t.Fatal(err)
	}
}

// run runs nemo in the folder. Nothing answers at the address of its Docker.
func (env *testEnv) run(args ...string) (output string, err error) {
	env.t.Helper()
	command := exec.CommandContext(env.t.Context(), nemoProgram, args...)
	command.Dir = env.folder
	command.Env = append(os.Environ(),
		"NEMO_HOME="+filepath.Join(env.folder, "home"),
		"DOCKER_HOST=tcp://127.0.0.1:1",
	)
	content, err := command.CombinedOutput()
	return string(content), err
}

func (env *testEnv) mustRun(args ...string) string {
	env.t.Helper()
	output, err := env.run(args...)
	if err != nil {
		env.t.Fatalf("nemo %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return output
}

func (env *testEnv) checkContains(output string, expectedTexts ...string) {
	env.t.Helper()
	for _, expectedText := range expectedTexts {
		if !strings.Contains(output, expectedText) {
			env.t.Errorf("expected %q in:\n%s", expectedText, output)
		}
	}
}

func TestVersion(t *testing.T) {
	env := newTestEnv(t)
	env.checkContains(env.mustRun("--version"), "nemo version ")
}

// A person builds a bundle, copies it to another folder, and saves a stack that uses it.
func TestBundleAndStack(t *testing.T) {
	env := newTestEnv(t)
	env.writeImage("gill.oci")
	env.writeImage("web-image.oci")
	env.writeFile("compose.yaml", `x-nemo-bundle:
  name: web
  version: 1.0.0
services:
  web:
    image: web:dev
`)

	env.mustRun("bundle", "build", "-f", "compose.yaml", "--installer", "oci:gill.oci", "--image", "web:dev=oci:web-image.oci", "-o", "oci:build/web.oci")
	env.mustRun("bundle", "copy", "oci:build/web.oci", "oci:kit/web.oci")
	env.checkContains(env.mustRun("bundle", "inspect", "oci:kit/web.oci"), "web", "1.0.0")

	env.writeFile("shop.yaml", `schemaVersion: 1
name: shop
remote: oci:kit/{{ .Component }}.oci
target:
  orchestrator: compose
  images: load
installations:
  - name: web
    bundle:
      version: 1.0.0
`)
	env.mustRun("stack", "import", "shop.yaml", "--yes")
	env.checkContains(env.mustRun("stack", "ls"), "shop", "saved (current)")
	// The path is made absolute: another folder works too.
	env.checkContains(env.mustRun("stack", "inspect"), filepath.Join("My Stacks é", "kit"))
	// A second import replaces the file that nemo saved.
	env.mustRun("stack", "import", "shop.yaml", "--yes")
	env.mustRun("stack", "rm", "shop")
	if output := env.mustRun("stack", "ls"); strings.Contains(output, "shop") {
		t.Errorf("expected no stack left, got:\n%s", output)
	}
}

func TestDockerThatDoesNotAnswer(t *testing.T) {
	env := newTestEnv(t)
	env.writeFile("shop.yaml", `schemaVersion: 1
name: shop
target:
  orchestrator: compose
installations: []
`)
	output, err := env.run("up", "-f", "shop.yaml")
	if err == nil {
		t.Fatalf("expected a failure, got:\n%s", output)
	}
	env.checkContains(output, "error: ", "tcp://127.0.0.1:1")
}
