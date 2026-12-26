package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"

	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
)

// Wait waits until the container stops, and copies the outputs out of it.
func (d *Driver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	dockerClient, err := d.connect()
	if err != nil {
		return driver.Exit{}, err
	}
	foundContainer, err := findContainer(ctx, dockerClient, runReference)
	if err != nil {
		return driver.Exit{}, err
	}
	if foundContainer.State == container.StateCreated {
		// The nemo that created the container was killed before the start, or its
		// request to start it was lost. ContainerWait would return the exit code 0.
		return driver.Exit{
			Code:         -1,
			Message:      "the installer never started",
			NeverStarted: true,
		}, nil
	}

	exitCode, err := dockerClient.ContainerWait(ctx, foundContainer.ID)
	if err != nil {
		return driver.Exit{}, err
	}
	exit := driver.Exit{
		Code:    int(exitCode),
		Outputs: map[string][]byte{},
	}
	if exitCode != 0 {
		exit.Message = fmt.Sprintf("the installer exited with code %d", exitCode)
	}

	// A bundle may declare several outputs with the same path.
	outputNamesByPath := map[string][]string{}
	outputDirectories := map[string]bool{}
	for outputName, outputPath := range outputPaths {
		cleanPath := path.Clean(outputPath)
		outputNamesByPath[cleanPath] = append(outputNamesByPath[cleanPath], outputName)
		outputDirectories[path.Dir(cleanPath)] = true
	}

	for _, directory := range slices.Sorted(maps.Keys(outputDirectories)) {
		content, err := dockerClient.ContainerCopyFrom(ctx, foundContainer.ID, directory)
		if err != nil {
			if !docker.IsNotFound(err) {
				return driver.Exit{}, fmt.Errorf("reading the outputs in %s: %w", directory, err)
			}
			// Docker returns the same error for a missing directory, which
			// means that there is no output, and for a missing container, which
			// is a failure.
			if _, err := dockerClient.ContainerInspect(ctx, foundContainer.ID); err != nil {
				return driver.Exit{}, fmt.Errorf("reading the outputs in %s: %w", directory, err)
			}
			continue
		}

		archive := tar.NewReader(content)
		for {
			header, err := archive.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				content.Close()
				return driver.Exit{}, fmt.Errorf("reading the outputs in %s: %w", directory, err)
			}
			// The names in the archive of Docker start at the parent of the
			// directory.
			outputNames := outputNamesByPath[path.Join(path.Dir(directory), header.Name)]
			if len(outputNames) == 0 {
				continue
			}
			if header.Typeflag != tar.TypeReg {
				exit.LostOutputs = append(exit.LostOutputs, outputNames...)
				continue
			}
			value, err := io.ReadAll(archive)
			if err != nil {
				content.Close()
				return driver.Exit{}, fmt.Errorf("reading the outputs in %s: %w", directory, err)
			}
			for _, outputName := range outputNames {
				exit.Outputs[outputName] = value
			}
		}
		content.Close()
	}
	return exit, nil
}
