package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/pkg/driver"
)

// fakeTerminal is a buffer that nemo takes for a terminal.
type fakeTerminal struct {
	bytes.Buffer
}

func (*fakeTerminal) IsTerminal() bool { return true }

// runOnTerminal runs a command whose stdout and stderr are one terminal.
func (env *testEnv) runOnTerminal(args ...string) string {
	env.t.Helper()
	terminal := &fakeTerminal{}
	if exitCode := env.executeNemo(env.t.Context(), terminal, terminal, args, env.engineOptions()); exitCode != 0 {
		env.t.Fatalf("nemo %s: %s", strings.Join(args, " "), terminal.String())
	}
	return terminal.String()
}

func TestProgressOnTerminal(t *testing.T) {
	tests := []struct {
		name     string
		term     string
		args     []string
		expected string
		isLive   bool
	}{
		{name: "live", term: "xterm-256color", expected: "shop · up · 4/4 done", isLive: true},
		{name: "plain", term: "xterm-256color", args: []string{"--progress", "plain"}, expected: "plan: web: install"},
		{name: "json", term: "xterm-256color", args: []string{"--progress", "json"}, expected: `"kind":"plan"`},
		{name: "terminal without cursor", term: "dumb", expected: "plan: web: install"},
		{name: "unknown terminal", term: "", expected: "plan: web: install"},
	}
	if runtime.GOOS == "windows" {
		// Windows has no TERM: its terminal is known without it.
		unknownTerminal := &tests[len(tests)-1]
		unknownTerminal.expected = "shop · up · 4/4 done"
		unknownTerminal.isLive = true
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			t.Setenv("TERM", tc.term)
			t.Setenv("NO_COLOR", "1")
			shopFile := env.writeFile("shop.yaml", shopYAML)

			text := env.runOnTerminal(append([]string{"up", "-f", shopFile}, tc.args...)...)

			if !strings.Contains(ansi.Strip(text), tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, text)
			}
			if isLive := strings.Contains(text, ansi.EraseScreenBelow); isLive != tc.isLive {
				t.Errorf("expected a live view: %v, got %q", tc.isLive, text)
			}
		})
	}
}

// Two installations are at work at once: --all shows their services too.
func TestUpAllServices(t *testing.T) {
	for _, showsAll := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			session := newTerminalSession(t, false)
			t.Setenv("TERM", "xterm")
			shopFile := session.writeFile("shop.yaml", shopYAML)
			args := []string{"up", "-f", shopFile}
			if showsAll {
				args = append(args, "--all")
			}
			terminal := &fakeTerminal{}

			session.executeNemo(t.Context(), terminal, terminal, args, session.engineOptions())

			hasServicesOfTwo := false
			for frame := range strings.SplitSeq(terminal.String(), ansi.EraseScreenBelow) {
				if strings.Contains(frame, "2 working") && strings.Contains(ansi.Strip(frame), "◌ ") {
					hasServicesOfTwo = true
				}
			}
			if hasServicesOfTwo != showsAll {
				t.Errorf("--all %v: expected the services of two installations: %v, got the contrary", showsAll, showsAll)
			}
		})
	}
}

// The lines of the action are the result: no frame may erase them.
func TestInvokeOnTerminal(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("TERM", "xterm")
	vaultFile := env.installVault()
	env.handleVault(driver.Exit{}, "sealed", "2 keys left")

	text := env.runOnTerminal("installation", "invoke", "vault", "seal", "-f", vaultFile)

	if strings.Contains(text, ansi.EraseScreenBelow) || !strings.Contains(text, "sealed\n2 keys left\n") {
		t.Errorf("expected the lines of the action and no live view, got %q", text)
	}
}

// The value of an output goes to a variable as it is. On a terminal, the prompt comes next.
func TestOutputValueOnTerminal(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	args := []string{"installation", "outputs", "database", "url", "-f", shopFile}

	value := env.mustRun(args...).stdout
	if text := env.runOnTerminal(args...); text != value+"\n" {
		t.Errorf("expected %q and a line feed, got %q", value, text)
	}
}
