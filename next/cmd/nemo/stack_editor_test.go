package main

import (
	"cmp"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	enterKey  = "\r"
	upKey     = "\x1b[A"
	downKey   = "\x1b[B"
	ctrlCKey  = "\x03"
	eraseKeys = "\x15"
)

// personAtTerminal is a terminal, and a person who types on it.
type personAtTerminal struct {
	fakeTerminal
	stdin *io.PipeReader
}

func (p *personAtTerminal) Read(buffer []byte) (int, error) { return p.stdin.Read(buffer) }

// runWithPerson runs a command on the terminal of a person who types these answers. The
// person types an answer once nemo waits for it, so the test runs in a synctest bubble.
func (env *testEnv) runWithPerson(answers []string, args ...string) (stderr string, isFailed bool) {
	env.t.Helper()
	env.t.Setenv("TERM", "xterm-256color")
	stdin, keyboard := io.Pipe()
	person := &personAtTerminal{stdin: stdin}
	env.stdin = person
	defer func() { env.stdin = strings.NewReader("") }()

	typedCount := 0
	typing := make(chan struct{})
	go func() {
		defer close(typing)
		for i, answer := range answers {
			synctest.Wait()
			if i == len(answers)-1 && env.beforeLastAnswer != nil {
				env.beforeLastAnswer()
			}
			if _, err := io.WriteString(keyboard, answer); err != nil {
				return
			}
			typedCount++
		}
	}()
	var stderrText strings.Builder
	exitCode := env.executeNemo(env.t.Context(), person, &stderrText, args, env.engineOptions())
	_ = stdin.Close()
	<-typing
	time.Sleep(time.Second) // the last turn of the spinner
	if typedCount != len(answers) {
		env.t.Fatalf("nemo %s ended after %d answers of %d: %s", strings.Join(args, " "), typedCount, len(answers), stderrText.String())
	}
	return stderrText.String(), exitCode != 0
}

func (env *testEnv) readSavedManifest(stackName string) string {
	env.t.Helper()
	data, err := os.ReadFile(filepath.Join(env.home, stackName, "manifest.yaml"))
	if err != nil {
		env.t.Fatal(err)
	}
	return string(data)
}

func TestStackCreate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)

		stderr, isFailed := env.runWithPerson([]string{
			"shop" + enterKey,
			enterKey,
			"registry.example.com/shop" + enterKey,
			"database" + enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
		}, "stack", "create")

		if isFailed || !strings.Contains(stderr, "Created stack shop, which is now the current stack. To deploy it, run nemo up\n") {
			t.Errorf("expected the stack created, got %q", stderr)
		}
		env.mustRun("up")
	})
}

func TestStackEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))

		// The cursor starts on the last line, which saves. log-level is the parameter
		// of api, above the credential.
		stderr, isFailed := env.runWithPerson([]string{
			upKey + upKey + enterKey,
			eraseKeys + "debug" + enterKey,
			downKey + downKey + enterKey,
		}, "stack", "edit")

		if isFailed || stderr != "Changed the manifest of stack shop. To apply it, run nemo up\n" {
			t.Errorf("expected the manifest changed, got %q", stderr)
		}
		if savedManifest := env.readSavedManifest("shop"); !strings.Contains(savedManifest, "      name: api\n      parameters:\n        log-level: debug\n") {
			t.Errorf("expected the new parameter in the manifest, got:\n%s", savedManifest)
		}
	})
}

func TestStackEditWithoutSaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
		manifestBefore := env.readSavedManifest("shop")

		stderr, isFailed := env.runWithPerson([]string{ctrlCKey}, "stack", "edit")

		if !isFailed || !strings.Contains(stderr, "stack shop was not changed: the editor was closed without saving") {
			t.Errorf("expected a failure, got %q", stderr)
		}
		if manifestAfter := env.readSavedManifest("shop"); manifestAfter != manifestBefore {
			t.Errorf("expected the manifest unchanged, got:\n%s", manifestAfter)
		}
		// The lock is released.
		env.mustRun("stack", "set", "--param", "log-level=debug", "--lock-timeout", "0s")
	})
}

func TestStackImportWithEditor(t *testing.T) {
	tests := []struct {
		name            string
		flags           []string
		manifestYAML    string
		answers         []string
		expectedStderr  string
		expectedFailure bool
	}{
		{
			name:           "saved in the editor",
			answers:        []string{enterKey},
			expectedStderr: "Saved the manifest of stack shop, which is now the current stack\n",
		},
		{
			name:            "not saved in the editor",
			answers:         []string{ctrlCKey},
			expectedStderr:  "shop.yaml was not imported: the editor was closed without saving",
			expectedFailure: true,
		},
		{
			name:           "completed in the editor",
			manifestYAML:   strings.Replace(shopYAML, "version: 16.2.0", "version: ''", 1),
			answers:        []string{enterKey, enterKey, enterKey},
			expectedStderr: "Saved the manifest of stack shop, which is now the current stack\n",
		},
		{
			name:           "without a name, which the person gives",
			manifestYAML:   strings.Replace(shopYAML, "name: shop\n", "", 1),
			answers:        []string{enterKey, "shop" + enterKey, enterKey},
			expectedStderr: "Saved the manifest of stack shop, which is now the current stack\n",
		},
		{
			name:            "without a name and without the editor",
			flags:           []string{"--yes"},
			manifestYAML:    strings.Replace(shopYAML, "name: shop\n", "", 1),
			expectedStderr:  "give another one with --name",
			expectedFailure: true,
		},
		{
			name:         "with another name",
			manifestYAML: strings.Replace(shopYAML, "name: shop\n", "name: bakery\n", 1),
			// Name is the first line that the cursor stops on.
			answers:        []string{strings.Repeat(upKey, 40) + enterKey, eraseKeys + "shop" + enterKey, strings.Repeat(downKey, 40) + enterKey},
			expectedStderr: "Saved the manifest of stack shop, which is now the current stack\n",
		},
		{
			name:            "not complete, without the editor",
			flags:           []string{"--yes"},
			manifestYAML:    strings.Replace(shopYAML, "version: 16.2.0", "version: ''", 1),
			expectedStderr:  "version is required",
			expectedFailure: true,
		},
		{
			name:           "without the editor",
			flags:          []string{"--yes"},
			expectedStderr: "Saved the manifest of stack shop, which is now the current stack\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				env := newTestEnv(t)
				args := append([]string{"stack", "import", env.writeFile("shop.yaml", cmp.Or(tc.manifestYAML, shopYAML))}, tc.flags...)

				stderr, isFailed := env.runWithPerson(tc.answers, args...)

				if isFailed != tc.expectedFailure || !strings.Contains(stderr, tc.expectedStderr) {
					t.Errorf("expected %q, got %q", tc.expectedStderr, stderr)
				}
				_, err := os.Stat(filepath.Join(env.home, "shop", "manifest.yaml"))
				if isSaved := err == nil; isSaved == tc.expectedFailure {
					t.Errorf("expected the manifest saved: %v, got %v", !tc.expectedFailure, isSaved)
				}
			})
		})
	}
}

// A person who changed the saved file by hand corrects it in the editor.
func TestStackEditInvalidManifest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
		manifestPath := filepath.Join(env.home, "shop", "manifest.yaml")
		invalidManifest := strings.Replace(env.readSavedManifest("shop"), "version: 16.2.0", "version: ''", 1)
		if err := os.WriteFile(manifestPath, []byte(invalidManifest), 0o600); err != nil {
			t.Fatal(err)
		}
		env.mustFail("version is required", "stack", "set", "--param", "log-level=debug")

		stderr, isFailed := env.runWithPerson([]string{enterKey, enterKey, enterKey}, "stack", "edit")

		if isFailed || !strings.Contains(stderr, "Changed the manifest of stack shop") {
			t.Errorf("expected the manifest changed, got %q", stderr)
		}
		env.mustRun("stack", "set", "--param", "log-level=debug")
	})
}

func TestStackEditHoldsTheLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
		var otherCommand commandResult
		env.beforeLastAnswer = func() {
			otherCommand = env.runCommand("stack", "set", "--param", "log-level=debug", "--lock-timeout", "0s")
		}

		_, isFailed := env.runWithPerson([]string{enterKey}, "stack", "edit")

		if isFailed {
			t.Error("expected the manifest saved")
		}
		if !otherCommand.failed || !strings.Contains(otherCommand.stderr, "is locked by nemo stack edit") {
			t.Errorf("expected the other command to fail on the lock, got %+v", otherCommand)
		}
	})
}

// The import replaces the saved manifest: nobody changes it while the editor is open.
func TestStackImportHoldsTheLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		shopFile := env.writeFile("shop.yaml", shopYAML)
		env.mustRun("stack", "import", shopFile)
		var otherCommand commandResult
		env.beforeLastAnswer = func() {
			otherCommand = env.runCommand("stack", "set", "--param", "log-level=debug", "--lock-timeout", "0s")
		}

		_, isFailed := env.runWithPerson([]string{enterKey}, "stack", "import", shopFile)

		if isFailed {
			t.Error("expected the manifest saved")
		}
		if !otherCommand.failed || !strings.Contains(otherCommand.stderr, "is locked by nemo stack import") {
			t.Errorf("expected the other command to fail on the lock, got %+v", otherCommand)
		}
	})
}

// Somebody else saves a stack with the name that the person has just typed.
func TestStackImportWithNameTakenMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		bakeryFile := env.writeFile("bakery.yaml", strings.Replace(shopYAML, "name: shop\n", "name: bakery\n", 1))
		shopFile := env.writeFile("shop.yaml", strings.Replace(shopYAML, "log-level: info", "log-level: debug", 1))
		env.beforeLastAnswer = func() { env.runCommand("stack", "import", "--yes", shopFile) }

		stderr, isFailed := env.runWithPerson([]string{
			strings.Repeat(upKey, 40) + enterKey,
			eraseKeys + "shop" + enterKey,
			strings.Repeat(downKey, 40) + enterKey,
		}, "stack", "import", bakeryFile)

		if !isFailed || !strings.Contains(stderr, "stack shop already exists") {
			t.Errorf("expected a failure, got %q", stderr)
		}
		if savedManifest := env.readSavedManifest("shop"); !strings.Contains(savedManifest, "log-level: debug") {
			t.Errorf("expected the manifest of the other person kept, got:\n%s", savedManifest)
		}
	})
}

// Somebody else creates the same stack while the editor is open.
func TestStackCreateTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		manifestPath := env.writeFile("shop.yaml", shopYAML)
		env.beforeLastAnswer = func() { env.runCommand("stack", "import", "--yes", manifestPath) }

		stderr, isFailed := env.runWithPerson([]string{
			enterKey,
			"registry.example.com/shop" + enterKey,
			"database" + enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
		}, "stack", "create", "shop")

		if !isFailed || !strings.Contains(stderr, "stack shop already exists") {
			t.Errorf("expected a failure, got %q", stderr)
		}
		if savedManifest := env.readSavedManifest("shop"); !strings.Contains(savedManifest, "name: api") {
			t.Errorf("expected the manifest of the other person kept, got:\n%s", savedManifest)
		}
	})
}

func TestStackEditUnknownStack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		stderr, isFailed := env.runWithPerson(nil, "stack", "edit", "missing")
		if !isFailed || !strings.Contains(stderr, "stack missing not found") {
			t.Errorf("expected the stack not found, got %q", stderr)
		}
		stderr, isFailed = env.runWithPerson(nil, "stack", "edit")
		if !isFailed || !strings.Contains(stderr, "no current stack: run nemo stack edit NAME") {
			t.Errorf("expected no current stack, got %q", stderr)
		}
	})
}

func TestEditorWithoutTerminal(t *testing.T) {
	env := newTestEnv(t)
	env.mustFail("without one, write the manifest, then run nemo stack import FILE", "stack", "create", "shop")
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustFail("without one, run nemo stack set", "stack", "edit")
}

func TestStackCreateWithBadName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newTestEnv(t)
		env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
		if err := os.MkdirAll(filepath.Join(env.home, "damaged"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(env.home, "damaged", "manifest.yaml"), []byte("name: ["), 0o600); err != nil {
			t.Fatal(err)
		}
		tests := []struct {
			stackName string
			expected  string
		}{
			{stackName: "damaged", expected: "stack damaged already exists"},
			{stackName: "shop", expected: "stack shop already exists: to change it, run nemo stack edit shop"},
			{stackName: "My Shop", expected: "invalid stack name My Shop"},
		}
		for _, tc := range tests {
			stderr, isFailed := env.runWithPerson(nil, "stack", "create", tc.stackName)
			if !isFailed || !strings.Contains(stderr, tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, stderr)
			}
		}

		// The editor also refuses a name that the person types.
		stderr, _ := env.runWithPerson([]string{
			"shop" + enterKey,
			eraseKeys + "other" + enterKey,
			enterKey,
			"registry.example.com/shop" + enterKey,
			"database" + enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
			enterKey,
		}, "stack", "create")
		if !strings.Contains(stderr, "Created stack other") {
			t.Errorf("expected the stack created with the second name, got %q", stderr)
		}
	})
}
