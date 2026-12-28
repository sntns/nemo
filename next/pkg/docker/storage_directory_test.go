package docker_test

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"testing"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// provisionDocker is a Docker that keeps the requests of a provision, and the
// directories that are copied into the container.
type provisionDocker struct {
	client.APIClient
	copyError   error
	requests    []string
	directories []string
	// existingPaths are in the storage already.
	existingPaths []string
	statError     error
}

func (d *provisionDocker) VolumeCreate(context.Context, client.VolumeCreateOptions) (client.VolumeCreateResult, error) {
	d.requests = append(d.requests, "create volume")
	return client.VolumeCreateResult{}, nil
}

func (d *provisionDocker) VolumeRemove(ctx context.Context, _ string, _ client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	d.requests = append(d.requests, "remove volume")
	return client.VolumeRemoveResult{}, ctx.Err()
}

func (d *provisionDocker) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	return client.ImageInspectResult{}, nil
}

func (d *provisionDocker) ContainerCreate(context.Context, client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	d.requests = append(d.requests, "create container")
	return client.ContainerCreateResult{ID: "0123456789abcdef"}, nil
}

func (d *provisionDocker) ContainerStop(context.Context, string, client.ContainerStopOptions) (client.ContainerStopResult, error) {
	return client.ContainerStopResult{}, nil
}

func (d *provisionDocker) ContainerRemove(context.Context, string, client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	d.requests = append(d.requests, "remove container")
	return client.ContainerRemoveResult{}, nil
}

func (d *provisionDocker) ContainerStatPath(_ context.Context, _ string, options client.ContainerStatPathOptions) (client.ContainerStatPathResult, error) {
	if d.statError != nil {
		return client.ContainerStatPathResult{}, d.statError
	}
	if !slices.Contains(d.existingPaths, options.Path) {
		return client.ContainerStatPathResult{}, errdefs.Errorf(errdefs.ErrNotFound, "no %s", options.Path)
	}
	return client.ContainerStatPathResult{}, nil
}

func (d *provisionDocker) CopyToContainer(_ context.Context, _ string, options client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	d.requests = append(d.requests, "copy")
	archiveReader := tar.NewReader(options.Content)
	for {
		header, err := archiveReader.Next()
		if errors.Is(err, io.EOF) {
			return client.CopyToContainerResult{}, d.copyError
		}
		if err != nil {
			return client.CopyToContainerResult{}, err
		}
		d.directories = append(d.directories, header.Name)
	}
}

func TestStorageDirectoryCreate(t *testing.T) {
	errFull := errors.New("no space left on device")
	tests := []struct {
		name      string
		copyError error
	}{
		{name: "it succeeds", copyError: nil},
		{name: "the copy fails", copyError: errFull},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeDocker := &provisionDocker{copyError: tc.copyError}

			err := docker.New(fakeDocker).StorageDirectoryCreate(t.Context(), "gill", "", target.VolumeProvision{Directory: "shop/data/"})

			if !errors.Is(err, tc.copyError) {
				t.Errorf("expected the error %v, got %v", tc.copyError, err)
			}
			// The directory comes with its parents.
			expectedDirectories := []string{"shop/", "shop/data/"}
			if !slices.Equal(fakeDocker.directories, expectedDirectories) {
				t.Errorf("expected the directories %q, got %q", expectedDirectories, fakeDocker.directories)
			}
			// Nothing temporary is left, whether the copy succeeds or not.
			expectedRequests := []string{"create volume", "create container", "copy", "remove container", "remove volume"}
			if !slices.Equal(fakeDocker.requests, expectedRequests) {
				t.Errorf("expected the requests %q, got %q", expectedRequests, fakeDocker.requests)
			}
		})
	}
}

// A copy would give the directories to root, with other rights.
func TestStorageDirectoryCreateExisting(t *testing.T) {
	tests := map[string]struct {
		existingPaths       []string
		expectedDirectories []string
	}{
		"its parent": {
			existingPaths:       []string{"/provision/shop"},
			expectedDirectories: []string{"shop/data/"},
		},
		"the directory": {
			existingPaths:       []string{"/provision/shop", "/provision/shop/data"},
			expectedDirectories: nil,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fakeDocker := &provisionDocker{existingPaths: tc.existingPaths}

			err := docker.New(fakeDocker).StorageDirectoryCreate(t.Context(), "gill", "", target.VolumeProvision{Directory: "shop/data"})
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(fakeDocker.directories, tc.expectedDirectories) {
				t.Errorf("expected the directories %q, got %q", tc.expectedDirectories, fakeDocker.directories)
			}
		})
	}
}

// A directory that may exist is not copied: its owner and its rights would change.
func TestStorageDirectoryCreateUnreadable(t *testing.T) {
	fakeDocker := &provisionDocker{statError: errors.New("stale file handle")}

	err := docker.New(fakeDocker).StorageDirectoryCreate(t.Context(), "gill", "", target.VolumeProvision{Directory: "shop/data"})

	expectedError := "looking for the directory shop in the storage: stale file handle"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
	if len(fakeDocker.directories) > 0 {
		t.Errorf("expected no copy, got %q", fakeDocker.directories)
	}
}

// A directory outside the storage is refused before anything is created.
func TestStorageDirectoryCreateInvalid(t *testing.T) {
	for _, directory := range []string{"/etc", "../etc", "shop/../../etc", ".", ""} {
		t.Run(directory, func(t *testing.T) {
			fakeDocker := &provisionDocker{}

			err := docker.New(fakeDocker).StorageDirectoryCreate(t.Context(), "gill", "", target.VolumeProvision{Directory: directory})

			expectedError := "invalid directory " + strconv.Quote(directory) + ": expected the path of a directory in the storage"
			if err == nil || err.Error() != expectedError {
				t.Errorf("expected the error %q, got %v", expectedError, err)
			}
			if len(fakeDocker.requests) > 0 {
				t.Errorf("expected no request, got %q", fakeDocker.requests)
			}
		})
	}
}
