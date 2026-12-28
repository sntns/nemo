package stack

import (
	"bytes"
	"testing"

	"github.com/sntns/nemo/next/cli/command"
)

type fakeTerminal struct {
	bytes.Buffer
}

func (*fakeTerminal) IsTerminal() bool { return true }

func TestCanOpenEditor(t *testing.T) {
	tests := []struct {
		name             string
		isInputTerminal  bool
		isOutputTerminal bool
		term             string
		expected         bool
	}{
		{name: "terminal", isInputTerminal: true, isOutputTerminal: true, term: "xterm-256color", expected: true},
		{name: "input from a file", isOutputTerminal: true, term: "xterm-256color"},
		{name: "output to a file", isInputTerminal: true, term: "xterm-256color"},
		{name: "terminal that only takes lines", isInputTerminal: true, isOutputTerminal: true, term: "dumb"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TERM", tc.term)
			options := []command.CLIOption{
				command.WithHome(t.TempDir()),
				command.WithInputStream(&bytes.Buffer{}),
				command.WithOutputStream(&bytes.Buffer{}),
			}
			if tc.isInputTerminal {
				options = append(options, command.WithInputStream(&fakeTerminal{}))
			}
			if tc.isOutputTerminal {
				options = append(options, command.WithOutputStream(&fakeTerminal{}))
			}
			nemoCli, err := command.NewNemoCli(options...)
			if err != nil {
				t.Fatal(err)
			}
			if isPossible := canOpenEditor(nemoCli); isPossible != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, isPossible)
			}
		})
	}
}
