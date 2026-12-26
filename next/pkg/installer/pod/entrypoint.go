package pod

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/sntns/nemo/next/pkg/contract"
)

// RunEntrypoint runs the command after "--", which is the installer, and
// forwards to it the signals that end a pod. When the installer has ended, it
// prints its sealed outputs, even if the installer failed, and returns its exit
// code. If a signal ended the installer, the code is 128 plus the number of the
// signal, as in a shell.
func RunEntrypoint(args []string, out *os.File) (int, error) {
	return runInstaller(args, out, contract.SealKeyPath)
}

// runInstaller does the work of RunEntrypoint. The tests give another
// sealKeyPath.
func runInstaller(args []string, out *os.File, sealKeyPath string) (int, error) {
	if len(args) < 2 || args[0] != "--" {
		return 0, errors.New("usage: gill entrypoint -- COMMAND [ARGUMENT...]")
	}
	sealKey, err := os.ReadFile(sealKeyPath)
	if err != nil {
		return 0, err
	}
	// The installer must not read the key.
	if err := os.Remove(sealKeyPath); err != nil {
		return 0, err
	}
	var outputPaths map[string]string
	if err := json.Unmarshal([]byte(os.Getenv(contract.OutputsEnv)), &outputPaths); err != nil {
		return 0, fmt.Errorf("%s: %w", contract.OutputsEnv, err)
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(signals)

	command := exec.Command(args[1], args[2:]...)
	command.Stdout = out
	command.Stderr = os.Stderr
	command.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(variable, contract.OutputsEnv+"=") || strings.HasPrefix(variable, contract.OutputsRunEnv+"=")
	})
	if err := command.Start(); err != nil {
		return 0, err
	}
	commandEnded := make(chan struct{})
	go func() {
		for {
			select {
			case receivedSignal := <-signals:
				_ = command.Process.Signal(receivedSignal) //nolint:errcheck // it fails if the installer has ended
			case <-commandEnded:
				return
			}
		}
	}()
	err = command.Wait()
	close(commandEnded)
	var exitError *exec.ExitError
	if err != nil && !errors.As(err, &exitError) {
		return 0, err
	}
	exitCode := command.ProcessState.ExitCode()
	waitStatus, ok := command.ProcessState.Sys().(syscall.WaitStatus)
	if ok && waitStatus.Signaled() {
		exitCode = 128 + int(waitStatus.Signal())
	}

	// The last line of the installer may have no line break.
	fmt.Fprintln(out)
	outputs := map[string][]byte{}
	for outputName, outputPath := range outputPaths {
		content, err := os.ReadFile(outputPath)
		if err != nil {
			// nemo does not get this output. Print the reason in the log.
			if !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(out, "gill: output %s: %v\n", outputName, err)
			}
			continue
		}
		outputs[outputName] = content
	}
	sealedLines, err := contract.SealOutputs(sealKey, os.Getenv(contract.OutputsRunEnv), outputs)
	if err != nil {
		return exitCode, err
	}
	_, err = io.WriteString(out, strings.Join(sealedLines, "\n")+"\n")
	return exitCode, err
}
