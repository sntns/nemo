package formatter_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/creack/pty"
	"github.com/docker/cli/cli/streams"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/cli/command/formatter"
)

func setTerminalEnv(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	for _, name := range []string{"COLORTERM", "NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE", "TTY_FORCE"} {
		t.Setenv(name, "")
	}
}

func TestFprintKeepsTheEscapesOnATerminal(t *testing.T) {
	setTerminalEnv(t)
	ptmx, tty, err := pty.Open()
	require.NoError(t, err)
	defer ptmx.Close()
	read := make(chan []byte)
	go func() {
		var received bytes.Buffer
		_, _ = io.Copy(&received, ptmx)
		read <- received.Bytes()
	}()

	_, err = formatter.Fprint(streams.NewOut(tty), formatter.Red.Render("failed"), "\033[1A\033[2K")
	require.NoError(t, err)
	require.NoError(t, tty.Close())

	received := string(<-read)
	assert.Contains(t, received, "\033[31mfailed", "the color")
	assert.Contains(t, received, "\033[1A\033[2K", "the cursor moves")
}

func TestFprintWritesPlainTextElsewhere(t *testing.T) {
	setTerminalEnv(t)
	var output bytes.Buffer

	_, err := formatter.Fprintln(streams.NewOut(&output), formatter.Red.Render("failed"), "\033[1A")
	require.NoError(t, err)

	assert.Equal(t, "failed \n", output.String())
}
