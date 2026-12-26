package docker

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	// installerPath is the path of the program of an invocation image, as CNAB
	// defines it.
	installerPath = "/cnab/app/run"
	// Linux refuses an environment variable of 128 KiB or more, its name included.
	maxEnvironmentValueSize = 120 << 10
)

// Start pulls the image, creates the container, copies the inputs into it and
// starts it.
func (d *Driver) Start(ctx context.Context, operation driver.Operation) error {
	dockerClient, err := d.connect()
	if err != nil {
		return err
	}
	bundle, err := operation.ParseBundle()
	if err != nil {
		return err
	}

	// Host configuration
	hostConfig := &container.HostConfig{}
	if cnab.DockerExtension.RequiredBy(bundle.Bundle) && bundle.Docker != nil {
		hostConfig.Privileged = bundle.Docker.Privileged
	}
	if operation.Access != nil && operation.Access.Socket != "" {
		// The container is on the target, so it uses the socket. It does not
		// get the address and the keys that nemo itself uses.
		hostConfig.Mounts = []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: operation.Access.Socket,
				Target: target.DockerSocket,
			},
		}
		operation.Access = &target.Access{
			Environment: map[string]string{"DOCKER_HOST": "unix://" + target.DockerSocket},
		}
	}

	// Inputs
	environment, files, err := operation.BuildInputs(maxEnvironmentValueSize)
	if err != nil {
		return err
	}
	installerVariables := []string{}
	for _, name := range slices.Sorted(maps.Keys(environment)) {
		installerVariables = append(installerVariables, name+"="+environment[name])
	}

	// Image. An image that nemo loaded is never pulled, because no registry may
	// have it.
	imageName := operation.Image
	if operation.LoadedImage != "" {
		imageName = operation.LoadedImage
	}
	inspectedImage, err := dockerClient.ImageInspect(ctx, imageName)
	if err != nil {
		if !docker.IsNotFound(err) {
			return err
		}
		if operation.LoadedImage != "" {
			return errdefs.Errorf(errdefs.ErrNotFound, "image %s is no longer on the target", operation.Image)
		}

		endPullStep := event.StartStep(d.events, event.Event{
			RunID:    operation.RunID,
			Action:   event.ActionPull,
			Resource: "image:" + operation.Image,
		})
		registryLogin, err := dockerhost.EncodeRegistryLogin(d.keychain, operation.Image)
		if err != nil {
			endPullStep(err)
			return err
		}
		err = dockerClient.ImageEnsure(ctx, operation.Image, "", registryLogin)
		endPullStep(err)
		if err != nil {
			return err
		}

		inspectedImage, err = dockerClient.ImageInspect(ctx, operation.Image)
		if err != nil {
			return err
		}
	}

	// Container
	containerName := operation.RunObjectName()
	containerID, err := dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: containerName,
		Config: &container.Config{
			Image:        imageName,
			Env:          installerVariables,
			Entrypoint:   []string{installerPath},
			AttachStdout: true,
			AttachStderr: true,
			Labels: labels.NewRunLabels(labels.RunDescription{
				Stack:         operation.Stack,
				Installation:  operation.Installation,
				RunID:         operation.RunID,
				Target:        operation.Target.String(),
				Action:        operation.Action,
				Modifies:      operation.Modifies,
				PreviousRunID: operation.PreviousRunID,
			}),
		},
		HostConfig: hostConfig,
	})
	if err != nil {
		if errdefs.IsConflict(err) || errdefs.IsAlreadyExists(err) {
			return errdefs.Errorf(errdefs.ErrAlreadyExists, "another run of %s is still on the target, in container %s: wait until it ends, or stop it with: %s", operation.Installation, containerName, d.formatStopCommand(containerName))
		}
		return err
	}

	// Files. They may be secrets, so only the user of the image can read them.
	imageUser := ""
	if inspectedImage.Config != nil {
		imageUser = inspectedImage.Config.User
	}
	userID, groupID, err := findImageUser(ctx, dockerClient, containerID, imageUser)
	if err != nil {
		return err
	}
	var archive bytes.Buffer
	archiveWriter := tar.NewWriter(&archive)
	for _, filePath := range slices.Sorted(maps.Keys(files)) {
		if !path.IsAbs(filePath) {
			return errdefs.Errorf(errdefs.ErrInvalid, "file %s: the path must be absolute", filePath)
		}
		header := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     filePath,
			Mode:     0o600,
			Size:     int64(len(files[filePath])),
			Uid:      userID,
			Gid:      groupID,
		}
		if err := archiveWriter.WriteHeader(header); err != nil {
			return err
		}
		if _, err := archiveWriter.Write(files[filePath]); err != nil {
			return err
		}
	}
	if err := archiveWriter.Close(); err != nil {
		return err
	}
	// CopyUIDGID stays false. With it, Docker ignores the owners of the archive and
	// looks up the user of the image itself, but before its version 28 it refuses
	// a user that the image names by its ID.
	_, err = dockerClient.API().CopyToContainer(ctx, containerID, client.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         &archive,
	})
	if err != nil {
		return fmt.Errorf("copying the inputs into container %s: %w", containerName, err)
	}

	startError := dockerClient.ContainerStart(ctx, containerID)
	if startError != nil {
		// The answer of Docker may be lost, and the container started. It is a
		// failure only if the container is seen as not started.
		createdContainer, err := findContainer(context.WithoutCancel(ctx), dockerClient, operation.RunReference)
		if err != nil {
			// Nobody knows whether the container started. Wait will tell.
			return nil
		}
		if createdContainer.State == container.StateCreated {
			return startError
		}
	}
	return nil
}

// findImageUser returns the ID of the user that an image runs as, and that of its
// group. imageUser is the USER of the Dockerfile: a name or an ID, and maybe a
// group after a colon. A name is looked up in the file /etc/passwd of the
// container, which does not have to be started. If the name is not there, the
// result is root: Docker then refuses to start the container, and says why.
func findImageUser(ctx context.Context, dockerClient *docker.Client, containerID string, imageUser string) (userID int, groupID int, err error) {
	userName, groupName, _ := strings.Cut(imageUser, ":")
	if userName == "" {
		userName = "0"
	}

	userID, err = strconv.Atoi(userName)
	if err != nil {
		userID, groupID, err = findPasswdEntry(ctx, dockerClient, containerID, userName)
		if err != nil {
			return 0, 0, err
		}
	}

	// A group given by its name is not looked up: only the user can read the files.
	explicitGroupID, err := strconv.Atoi(groupName)
	if err == nil {
		groupID = explicitGroupID
	}
	return userID, groupID, nil
}

// findPasswdEntry returns the user ID and the group ID that the file /etc/passwd
// of a container gives to a user, or zeros if it does not have the user.
func findPasswdEntry(ctx context.Context, dockerClient *docker.Client, containerID string, userName string) (userID int, groupID int, err error) {
	content, err := dockerClient.ContainerCopyFrom(ctx, containerID, "/etc/passwd")
	if err != nil {
		if docker.IsNotFound(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	defer content.Close()
	archive := tar.NewReader(content)
	if _, err := archive.Next(); err != nil {
		return 0, 0, fmt.Errorf("reading /etc/passwd of the image: %w", err)
	}

	lines := bufio.NewScanner(archive)
	for lines.Scan() {
		// name:password:userID:groupID:comment:home:shell
		fields := strings.Split(lines.Text(), ":")
		if len(fields) < 4 || fields[0] != userName {
			continue
		}
		userID, userError := strconv.Atoi(fields[2])
		groupID, groupError := strconv.Atoi(fields[3])
		if err := errors.Join(userError, groupError); err != nil {
			return 0, 0, fmt.Errorf("reading /etc/passwd of the image: user %s: %w", userName, err)
		}
		return userID, groupID, nil
	}
	if err := lines.Err(); err != nil {
		return 0, 0, fmt.Errorf("reading /etc/passwd of the image: %w", err)
	}
	return 0, 0, nil
}
