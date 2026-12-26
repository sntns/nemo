// Command tool is an installer that another tool built: it writes in the file of its
// parameter, as Porter does, ends well at a SIGTERM, and leaves the last line that it prints
// without an end.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	parameterFile = "/cnab/app/porter/parameters/size"
	outputFile    = "/cnab/app/outputs/size"
)

func main() {
	if err := install(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Print("bye")
	// nemo reads the outputs of an installer whatever its code.
	os.Exit(7)
}

func install() error {
	stopSignals := make(chan os.Signal, 1)
	signal.Notify(stopSignals, syscall.SIGTERM)

	for _, variableName := range []string{"NEMO_RUN", "NEMO_OUTPUTS"} {
		if os.Getenv(variableName) != "" {
			return errors.New(variableName + " is reserved for nemo")
		}
	}

	givenSize, err := os.ReadFile(parameterFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(parameterFile, append(givenSize, " used"...), 0o600); err != nil {
		return err
	}
	size, err := os.ReadFile(parameterFile)
	if err != nil {
		return err
	}
	_, keyError := os.Stat("/nemo/bin/key")
	fmt.Printf("size %s, the key is there: %t\n", size, keyError == nil)

	if os.Getenv("WAITS") != "" {
		select {
		case <-stopSignals:
			size = []byte("stopped")
		case <-time.After(30 * time.Second):
		}
	}
	return os.WriteFile(outputFile, size, 0o600)
}
