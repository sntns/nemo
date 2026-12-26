// Package pod has the two commands that gill runs in the pod of an installer, for
// the Kubernetes driver. The installer may be that of any tool. Before the
// installer, gill prepare writes the inputs of the run where the pod mounts them.
// Then gill entrypoint starts the installer, and prints its sealed outputs in the
// log.
package pod

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sntns/nemo/next/pkg/contract"
)

// PrepareInputs writes the files of a run in the work folder. The files come
// from the folders of several Secrets, cut into chunks. It also copies gill and
// the key that seals the outputs into the bin folder. Every user can read and
// write the files, because the installer may run as any user, and because
// Porter writes in its inputs.
func PrepareInputs(args []string) error {
	flags := flag.NewFlagSet("gill prepare", flag.ContinueOnError)
	inputsFolder := flags.String("inputs", "", "the folder that has one folder for each Secret")
	workFolder := flags.String("work", "", "the folder to write the files in")
	binFolder := flags.String("bin", "", "the folder to write gill and the key in")
	if err := flags.Parse(args); err != nil {
		return err
	}

	indexPaths, err := filepath.Glob(filepath.Join(*inputsFolder, "*", contract.IndexEntry))
	if err != nil {
		return err
	}
	if len(indexPaths) != 1 {
		return fmt.Errorf("%s has %d Secrets with an entry %s instead of one", *inputsFolder, len(indexPaths), contract.IndexEntry)
	}
	indexContent, err := os.ReadFile(indexPaths[0])
	if err != nil {
		return err
	}
	var index contract.InputsIndex
	if err := json.Unmarshal(indexContent, &index); err != nil {
		return fmt.Errorf("%s: %w", indexPaths[0], err)
	}

	for _, inputFile := range index.Files {
		var content bytes.Buffer
		for _, chunk := range inputFile.Chunks {
			chunkContent, err := os.ReadFile(filepath.Join(*inputsFolder, chunk.Secret, chunk.Key))
			if err != nil {
				return err
			}
			content.Write(chunkContent)
		}
		if err := writeFile(filepath.Join(*workFolder, inputFile.PreparedPath), content.Bytes(), 0o666); err != nil {
			return err
		}
	}

	sealKey, err := os.ReadFile(filepath.Join(filepath.Dir(indexPaths[0]), contract.SealKeyEntry))
	if err != nil {
		return err
	}
	gillPath, err := os.Executable()
	if err != nil {
		return err
	}
	gillContent, err := os.ReadFile(gillPath)
	if err != nil {
		return err
	}
	return errors.Join(
		writeFile(filepath.Join(*binFolder, filepath.Base(contract.SealKeyPath)), sealKey, 0o444),
		writeFile(filepath.Join(*binFolder, filepath.Base(contract.GillPath)), gillContent, 0o755),
	)
}

// writeFile writes a file with exactly this mode, whatever the umask.
func writeFile(path string, content []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, content, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
