package stack

import (
	"fmt"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/stack"
)

// optional is the argument given, or nothing.
func optional(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// interactive refuses to open the editor without a terminal, and says what to do instead.
func interactive(streams command.Streams, name, instead string) error {
	if !streams.In().IsTerminal() || !streams.Out().IsTerminal() {
		return fmt.Errorf("%s opens an editor in a terminal: in a script, %s", name, instead)
	}
	return nil
}

// keep saves the stack in nemo's home, and makes it the current one.
func keep(nemoCli command.Cli, store *stack.Store, kept stack.Stack, format, done string) error {
	if err := store.Save(kept, format); err != nil {
		return err
	}
	if err := store.Use(kept.Name); err != nil {
		return err
	}
	path, err := store.Path(kept.Name)
	fmt.Fprintf(nemoCli.Err(), "Stack %s %s to %s, now the current one: nemo up\n", kept.Name, done, path)
	return err
}
