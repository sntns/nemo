//go:build unix

package pod

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/contract"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The installer may be any user, and Porter writes in the files that it is
// given.
func TestPrepareInputs(t *testing.T) {
	inputsFolder := t.TempDir()
	workFolder := t.TempDir()
	binFolder := t.TempDir()
	index, err := json.Marshal(contract.InputsIndex{
		Files: map[string]contract.InputFile{
			"/cnab/bundle.json": {
				PreparedPath: "files/0",
				Chunks: []contract.InputChunk{
					{Secret: "in-0", Key: "file.0.0"},
					{Secret: "in-1", Key: "file.0.1"},
				},
			},
			"/cnab/app/empty": {
				PreparedPath: "files/1",
				Chunks: []contract.InputChunk{
					{Secret: "in-1", Key: "file.1.0"},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(inputsFolder, "in-0/index"), string(index))
	writeTestFile(t, filepath.Join(inputsFolder, "in-0/key"), "k3y")
	writeTestFile(t, filepath.Join(inputsFolder, "in-0/file.0.0"), `{"name": `)
	writeTestFile(t, filepath.Join(inputsFolder, "in-1/file.0.1"), `"web"}`)
	writeTestFile(t, filepath.Join(inputsFolder, "in-1/file.1.0"), "")
	formerUmask := syscall.Umask(0o077)
	defer syscall.Umask(formerUmask)
	args := []string{"--inputs", inputsFolder, "--work", workFolder, "--bin", binFolder}

	if err := PrepareInputs(args); err != nil {
		t.Fatal(err)
	}

	expectedFiles := map[string]struct {
		content string
		mode    os.FileMode
	}{
		filepath.Join(workFolder, "files/0"): {content: `{"name": "web"}`, mode: 0o666},
		filepath.Join(workFolder, "files/1"): {content: "", mode: 0o666},
		filepath.Join(binFolder, "key"):      {content: "k3y", mode: 0o444},
	}
	for path, expectedFile := range expectedFiles {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != expectedFile.content {
			t.Errorf("%s: expected %q, got %q", path, expectedFile.content, content)
		}
		fileInfo, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fileInfo.Mode() != expectedFile.mode {
			t.Errorf("%s: expected the mode %s, got %s", path, expectedFile.mode, fileInfo.Mode())
		}
	}
	gillInfo, err := os.Stat(filepath.Join(binFolder, "gill"))
	if err != nil {
		t.Fatal(err)
	}
	if gillInfo.Mode() != 0o755 {
		t.Errorf("gill: expected the mode %s, got %s", os.FileMode(0o755), gillInfo.Mode())
	}

	if err := os.Remove(filepath.Join(inputsFolder, "in-1/file.0.1")); err != nil {
		t.Fatal(err)
	}
	if err := PrepareInputs(args); err == nil {
		t.Error("expected an error for a file that misses a part")
	}
}

// runShellInstaller runs a command of the shell as the installer. It returns the
// code, what a person reads in the log, and the outputs.
func runShellInstaller(t *testing.T, shellCommand string) (exitCode int, printedText string, outputs map[string][]byte) {
	t.Helper()
	folder := t.TempDir()
	runKeyPath := filepath.Join(folder, "key")
	writeTestFile(t, runKeyPath, "k3y")
	outputPaths, err := json.Marshal(map[string]string{
		"size":   filepath.Join(folder, "size"),
		"none":   filepath.Join(folder, "none"),
		"folder": filepath.Join(folder, "folder"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OUT", folder)
	t.Setenv(contract.OutputsRunEnv, "01RUN")
	t.Setenv(contract.OutputsEnv, string(outputPaths))
	logFile, err := os.Create(filepath.Join(folder, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()

	exitCode, err = runInstaller([]string{"--", "sh", "-c", shellCommand}, logFile, runKeyPath)
	if err != nil {
		t.Fatal(err)
	}

	logContent, err := os.ReadFile(logFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	outputReader := contract.NewOutputReader([]byte("k3y"), "01RUN")
	for line := range strings.Lines(string(logContent)) {
		if contract.IsSealedOutput(line) {
			outputReader.AddLine(line)
		} else {
			printedText += line
		}
	}
	outputs, _ = outputReader.CollectOutputs([]string{"size", "none"})
	if !outputReader.IsComplete() {
		t.Error("expected all the outputs to be read")
	}
	return exitCode, printedText, outputs
}

func TestRunInstaller(t *testing.T) {
	t.Run("an installer that fails", func(t *testing.T) {
		exitCode, printedText, outputs := runShellInstaller(t, `
			printf 10G > $OUT/size
			mkdir $OUT/folder
			test -e $OUT/key && echo it has the key
			echo "run: $NEMO_RUN$NEMO_OUTPUTS"
			printf bye
			exit 7`)
		if exitCode != 7 {
			t.Errorf("expected the code 7, got %d", exitCode)
		}
		if len(outputs) != 1 || string(outputs["size"]) != "10G" {
			t.Errorf("expected the output size alone, got %q", outputs)
		}
		if !strings.HasPrefix(printedText, "run: \nbye\n") {
			t.Errorf("expected neither the key nor nemo's variables, got %q", printedText)
		}
		if !strings.Contains(printedText, "gill: output folder: ") {
			t.Errorf("expected why the output folder is not read, got %q", printedText)
		}
	})

	t.Run("an installer that a signal ends", func(t *testing.T) {
		exitCode, _, _ := runShellInstaller(t, "kill -9 $$")
		if exitCode != 128+9 {
			t.Errorf("expected the code %d, got %d", 128+9, exitCode)
		}
	})

	// A cluster sends the signal to gill.
	t.Run("an installer that is given a signal", func(t *testing.T) {
		go func() {
			time.Sleep(500 * time.Millisecond)
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
		}()
		exitCode, _, outputs := runShellInstaller(t, `
			trap 'printf saved > $OUT/size; exit 3' TERM
			while :; do sleep 0.1; done`)
		if exitCode != 3 {
			t.Errorf("expected the code 3, got %d", exitCode)
		}
		if string(outputs["size"]) != "saved" {
			t.Errorf("expected the output saved, got %q", outputs["size"])
		}
	})

	t.Run("a program that is not there", func(t *testing.T) {
		runKeyPath := filepath.Join(t.TempDir(), "key")
		writeTestFile(t, runKeyPath, "k3y")
		if _, err := runInstaller([]string{"--", "/none/run"}, os.Stdout, runKeyPath); err == nil {
			t.Error("expected an error")
		}
	})
}
