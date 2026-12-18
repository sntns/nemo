// Command gill is the entrypoint of nemo's invocation image, /cnab/app/run.
// It has two roles:
//
//   - Run by a CNAB runtime, nemo or Porter, without arguments, it performs
//     the action of the bundle the runtime hands to the container: install,
//     upgrade, uninstall or validate.
//   - Run by itself on each machine of a swarm, as gill clean, it cleans the
//     Docker of that machine for an installation: the images of its
//     bundle's other versions, and on a purge its images and volumes, which
//     no manager reaches.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/installer"
	"github.com/sntns/nemo/pkg/installer/compose"
	"github.com/sntns/nemo/pkg/installer/swarm"
	"github.com/sntns/nemo/pkg/progress"
)

// orchestrators are the orchestrators this installer image knows. Run
// builds only the one the nemo-orchestrator parameter names.
var orchestrators = installer.Orchestrators{
	compose.Name: compose.New,
	swarm.Name:   swarm.New,
}

func main() {
	events, failure := progress.Installer(os.Getenv(progress.Variable), os.Stdout, os.Stderr)
	if err := run(events); err != nil {
		fmt.Fprintln(failure, "error:", err)
		os.Exit(1)
	}
}

func run(events progress.Sink) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch {
	case len(os.Args) == 1:
		return perform(ctx, events)
	case os.Args[1] == "clean":
		return clean(ctx, os.Args[2:], events)
	default:
		return fmt.Errorf("gill takes no arguments, as a CNAB runtime runs it, or clean: not %s", os.Args[1])
	}
}

// perform performs the CNAB action the runtime hands to the container.
func perform(ctx context.Context, events progress.Sink) error {
	operation, err := installer.ReadOperation(installer.Container{LookupEnv: os.LookupEnv, FS: os.DirFS("/"), WriteFile: writeFile})
	if err != nil {
		return err
	}
	return installer.Run(ctx, operation, orchestrators, events)
}

// writeFile writes a file of the container, readable by its user alone: an
// output may be sensitive.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// clean cleans the Docker of the machine: the images of the repositories
// but those to keep, and the volumes, each flag repeated.
func clean(ctx context.Context, args []string, events progress.Sink) error {
	var cleaning installer.Cleaning
	flags := flag.NewFlagSet("gill clean", flag.ContinueOnError)
	flags.Func("repository", "a repository whose images go, but those to keep", appendTo(&cleaning.Repositories))
	flags.Func("loaded", "a repository of them the images were loaded into under their own name: only the tags nemo gave them go", appendTo(&cleaning.Loaded))
	flags.Func("keep", "an image to keep, as repository@digest", appendTo(&cleaning.Keep))
	flags.Func("volume", "a volume to remove, with its data", appendTo(&cleaning.Volumes))
	flags.Func("volume-label", "a label key=value the volumes to remove carry", setIn(&cleaning.VolumeLabels))
	flags.Func("gone-label", "a label key=value of the containers to wait for the end of first", setIn(&cleaning.Gone))
	if err := flags.Parse(args); err != nil {
		return err
	}
	client, err := docker.Connect(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	cleaned, err := client.Clean(ctx, cleaning)
	installer.ReportCleaned(events, cleaned)
	return err
}

func appendTo(values *[]string) func(string) error {
	return func(value string) error {
		*values = append(*values, value)
		return nil
	}
}

func setIn(labels *map[string]string) func(string) error {
	return func(value string) error {
		key, label, ok := strings.Cut(value, "=")
		if !ok {
			return fmt.Errorf("%s is no key=value", value)
		}
		if *labels == nil {
			*labels = map[string]string{}
		}
		(*labels)[key] = label
		return nil
	}
}
