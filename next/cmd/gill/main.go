// Command gill is the installer of the bundles that nemo builds, and
// /cnab/app/run in their image. Without an argument, it performs the action
// that a CNAB runtime gives it. On a Kubernetes cluster, gill prepare runs
// before the installer of any bundle, and gill entrypoint starts it. On each
// node of a Swarm, gill node does what nemo asks of the Docker Engine of that node.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose"
	"github.com/sntns/nemo/next/pkg/installer/node"
	"github.com/sntns/nemo/next/pkg/installer/pod"
	"github.com/sntns/nemo/next/pkg/installer/swarm"
)

var deployerFactories = installer.Factories{
	compose.Name: compose.Open,
	swarm.Name:   swarm.Open,
}

func main() {
	command := ""
	args := os.Args[1:]
	if len(args) > 0 {
		command = args[0]
		args = args[1:]
	}
	var err error
	switch command {
	case "":
		err = runInstaller(os.Stdout)
	case "prepare":
		err = pod.PrepareInputs(args)
	case "entrypoint":
		var exitCode int
		exitCode, err = pod.RunEntrypoint(args, os.Stdout)
		if err == nil {
			os.Exit(exitCode)
		}
	case contract.NodeCommand:
		err = node.RunNodeCommand(context.Background(), args, os.Stdout)
	default:
		err = fmt.Errorf("unknown command %s: gill has the commands prepare, entrypoint and node. Without a command, gill runs the action in CNAB_ACTION", command)
	}
	if err != nil {
		// An action prints its failure itself.
		if command != "" {
			fmt.Fprintln(os.Stderr, "gill:", err)
		}
		os.Exit(1)
	}
}

// runInstaller performs the action of the bundle and prints how it went. It prints
// the JSON lines of the contract for nemo, and plain text for another runtime.
func runInstaller(output io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	_, runByNemo := os.LookupEnv(contract.VersionEnv)
	var events event.Sink = event.SinkFunc(func(e event.Event) { printEvent(output, e) })
	if runByNemo {
		events = contract.NewProgressSink(output)
	}

	operation, err := installer.ReadOperation(installer.InvocationContainer{
		LookupEnv: os.LookupEnv,
		FS:        os.DirFS("/"),
		WriteFile: writeOutputFile,
	})
	if err != nil {
		return reportFailure(ctx, output, runByNemo, err)
	}
	hasChanged, err := installer.RunOperation(ctx, operation, deployerFactories, events)
	if err != nil {
		return reportFailure(ctx, output, runByNemo, err)
	}
	if hasChanged {
		return nil
	}
	if runByNemo {
		return json.NewEncoder(output).Encode(contract.ProgressLine{Kind: contract.LineKindUnchanged})
	}
	fmt.Fprintln(output, "nothing changed")
	return nil
}

// printEvent prints an event as a line of text.
func printEvent(output io.Writer, e event.Event) {
	status := string(e.Status)
	if e.Kind == event.Warning {
		status = "warning"
	}
	if e.Resource == "" {
		fmt.Fprintln(output, status+": "+e.Text)
		return
	}
	resource := strings.Replace(e.Resource, ":", " ", 1)
	fmt.Fprintln(output, strings.TrimSpace(resource+": "+status+" "+e.Text))
}

// reportFailure prints why the action failed, and returns it.
func reportFailure(ctx context.Context, output io.Writer, runByNemo bool, err error) error {
	if ctx.Err() != nil {
		err = errors.New("stopped")
	}
	if runByNemo {
		return errors.Join(err, json.NewEncoder(output).Encode(contract.ProgressLine{
			Kind:  contract.LineKindError,
			Error: err.Error(),
		}))
	}
	fmt.Fprintln(output, "error: "+err.Error())
	return err
}

// writeOutputFile writes an output of the bundle. Only its owner can read it,
// because it may be a secret.
func writeOutputFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o600)
}
