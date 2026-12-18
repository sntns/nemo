package formatter

import (
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/colorprofile"
	"github.com/docker/cli/cli/streams"
)

// Fprint writes to the stream with the colors its terminal shows: on a
// terminal the escape sequences pass, elsewhere they are left out.
func Fprint(out *streams.Out, a ...any) (int, error) {
	return fmt.Fprint(writer(out), a...)
}

// Fprintln is Fprint ending with a newline.
func Fprintln(out *streams.Out, a ...any) (int, error) {
	return fmt.Fprintln(writer(out), a...)
}

func writer(out *streams.Out) io.Writer {
	profile := colorprofile.Detect(out, os.Environ())
	if out.IsTerminal() {
		profile = colorprofile.Env(os.Environ())
	}
	return &colorprofile.Writer{Forward: out, Profile: profile}
}
