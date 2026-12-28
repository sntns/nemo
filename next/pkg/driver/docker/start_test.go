package docker_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/docker/cli/cli/config"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/docker"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// getOnlyContainer returns the container of a Docker that has one.
func getOnlyContainer(t *testing.T, dockerEngine *fakeDocker) *fakeContainer {
	t.Helper()
	if len(dockerEngine.containers) != 1 {
		t.Fatalf("expected one container, got %d", len(dockerEngine.containers))
	}
	for _, onlyContainer := range dockerEngine.containers {
		return onlyContainer
	}
	return nil
}

// A later nemo finds the container of a run by its name and its labels, and the
// installers that are in the field read these variables and these files.
func TestStart(t *testing.T) {
	const imageName = "registry.example.com/shop/api" + imageDigest
	dockerEngine := newFakeDocker("json-file")
	dockerEngine.images[imageName] = func(*fakeContainer, <-chan struct{}) int { return 0 }
	dockerEngine.imageUser = "1000:1000"
	dockerDriver := docker.New(target.Endpoint{}, dockerEngine)
	operation := driver.Operation{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "api",
			RunID:        "01B",
			Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
		},
		Action:        "upgrade",
		Modifies:      true,
		PreviousRunID: "01A",
		Image:         imageName,
		Bundle:        []byte(`{"schemaVersion":"1.2.0","name":"api","version":"1.0.0","invocationImages":[{"imageType":"docker","image":"api:1"}]}`),
		Access:        &target.Access{Socket: "/run/user/1000/docker.sock"},
		Environment: map[string]string{
			"REGION":      "gra",
			"CNAB_ACTION": "upgrade",
		},
		Files: map[string][]byte{"/cnab/app/tfvars": []byte("a = 1")},
	}

	if err := dockerDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	startedContainer := getOnlyContainer(t, dockerEngine)
	createOptions := startedContainer.createOptions
	expectedName := "nemo-run.shop.api.c70dc4d2bf67.01A"
	if createOptions.Name != expectedName {
		t.Errorf("expected the name %s, got %s", expectedName, createOptions.Name)
	}
	expectedLabels := map[string]string{
		"io.nemo.installation": "api",
		"io.nemo.run":          "01B",
		"io.nemo.run-action":   "upgrade",
		"io.nemo.run-previous": "01A",
		"io.nemo.run-modifies": "true",
		"io.nemo.run-stack":    "shop",
		"io.nemo.run-target":   "c70dc4d2bf67248d979c84680015ac24",
	}
	if !maps.Equal(createOptions.Config.Labels, expectedLabels) {
		t.Errorf("expected the labels %q, got %q", expectedLabels, createOptions.Config.Labels)
	}
	if createOptions.Config.Image != imageName {
		t.Errorf("expected the image %s, got %s", imageName, createOptions.Config.Image)
	}
	if !slices.Equal(createOptions.Config.Entrypoint, []string{"/cnab/app/run"}) {
		t.Errorf("expected the entrypoint of CNAB, got %q", createOptions.Config.Entrypoint)
	}
	expectedVariables := []string{
		"CNAB_ACTION=upgrade",
		"DOCKER_HOST=unix:///var/run/docker.sock",
		"REGION=gra",
	}
	if !slices.Equal(createOptions.Config.Env, expectedVariables) {
		t.Errorf("expected the variables %q, got %q", expectedVariables, createOptions.Config.Env)
	}
	expectedMounts := []mount.Mount{
		{
			Type:   mount.TypeBind,
			Source: "/run/user/1000/docker.sock",
			Target: "/var/run/docker.sock",
		},
	}
	if !slices.Equal(createOptions.HostConfig.Mounts, expectedMounts) {
		t.Errorf("expected the mounts %+v, got %+v", expectedMounts, createOptions.HostConfig.Mounts)
	}

	filePaths := slices.Sorted(maps.Keys(startedContainer.files))
	expectedFilePaths := []string{"/cnab/app/tfvars", "/cnab/bundle.json"}
	if !slices.Equal(filePaths, expectedFilePaths) {
		t.Errorf("expected the files %q, got %q", expectedFilePaths, filePaths)
	}
	for filePath, header := range startedContainer.files {
		if header.Uid != 1000 || header.Mode != 0o600 {
			t.Errorf("expected %s to belong to the user 1000 with the mode 600, got the user %d and the mode %o", filePath, header.Uid, header.Mode)
		}
	}

	if _, err := dockerDriver.List(t.Context(), "shop", operation.Target); err != nil {
		t.Fatal(err)
	}
	expectedFilters := client.Filters{}.Add("label",
		"io.nemo.run-stack=shop",
		"io.nemo.run-target=c70dc4d2bf67248d979c84680015ac24",
	)
	if !maps.EqualFunc(dockerEngine.listFilters, expectedFilters, maps.Equal) {
		t.Errorf("expected the filters %v, got %v", expectedFilters, dockerEngine.listFilters)
	}
}

// The files may be secrets: only the user that the installer runs as reads them.
func TestStartGivesFilesToImageUser(t *testing.T) {
	const passwd = "root:x:0:0:root:/root:/bin/sh\n" +
		"broken\n" +
		"nonroot:x:65532:65531:nonroot:/home/nonroot:/sbin/nologin\n"
	testCases := []struct {
		name            string
		imageUser       string
		passwd          string
		expectedUserID  int
		expectedGroupID int
	}{
		{
			name:   "no user",
			passwd: passwd,
		},
		{
			name:           "ID",
			imageUser:      "1000",
			passwd:         passwd,
			expectedUserID: 1000,
		},
		{
			name:            "ID and group ID",
			imageUser:       "1000:1001",
			passwd:          passwd,
			expectedUserID:  1000,
			expectedGroupID: 1001,
		},
		{
			name:            "name",
			imageUser:       "nonroot",
			passwd:          passwd,
			expectedUserID:  65532,
			expectedGroupID: 65531,
		},
		{
			name:            "name and group ID",
			imageUser:       "nonroot:12",
			passwd:          passwd,
			expectedUserID:  65532,
			expectedGroupID: 12,
		},
		{
			name:            "name and group name",
			imageUser:       "nonroot:staff",
			passwd:          passwd,
			expectedUserID:  65532,
			expectedGroupID: 65531,
		},
		{
			name:      "name that is not in the image",
			imageUser: "ghost",
			passwd:    passwd,
		},
		{
			name:      "image without /etc/passwd",
			imageUser: "nonroot",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("local")
			dockerEngine.imageUser = testCase.imageUser
			dockerEngine.passwd = testCase.passwd
			operation := newOperation(drivertest.SucceedImage + imageDigest)

			if err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}

			header, ok := getOnlyContainer(t, dockerEngine).files[driver.BundlePath]
			if !ok {
				t.Fatal("expected the bundle.json in the container")
			}
			if header.Uid != testCase.expectedUserID || header.Gid != testCase.expectedGroupID {
				t.Errorf("expected the owner %d:%d, got %d:%d", testCase.expectedUserID, testCase.expectedGroupID, header.Uid, header.Gid)
			}
		})
	}
}

func TestStartWithLargeEnvironmentValue(t *testing.T) {
	testCases := []struct {
		name          string
		valueSize     int
		expectedError error
	}{
		{
			name:      "120 KiB",
			valueSize: 120 << 10,
		},
		{
			name:          "more than 120 KiB",
			valueSize:     120<<10 + 1,
			expectedError: errdefs.ErrUnsupported,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerDriver := docker.New(target.Endpoint{}, newFakeDocker("local"))
			operation := newOperation(drivertest.SucceedImage + imageDigest)
			operation.Environment = map[string]string{"LARGE": strings.Repeat("x", testCase.valueSize)}

			err := dockerDriver.Start(t.Context(), operation)

			if !errors.Is(err, testCase.expectedError) {
				t.Errorf("expected %v, got %v", testCase.expectedError, err)
			}
		})
	}
}

// The user reads what to do about the other run, and can type the command.
func TestStartBesideAnotherRun(t *testing.T) {
	dockerDriver := docker.New(target.Endpoint{Context: "staging"}, newFakeDocker("local"))
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	if err := dockerDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	nextOperation := operation
	nextOperation.RunID = "02"

	err := dockerDriver.Start(t.Context(), nextOperation)

	if !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Fatalf("expected already exists, got %v", err)
	}
	containerName := operation.RunObjectName()
	expectedText := "another run of database is still on the target, in container " + containerName +
		": wait until it ends, or stop it with: docker --context staging stop " + containerName
	if !strings.Contains(err.Error(), expectedText) {
		t.Errorf("expected %q, got %q", expectedText, err)
	}
}

// An installer is given every secret of its installation: only the image that the
// bundle was built with may run.
func TestStartChecksImage(t *testing.T) {
	testCases := []struct {
		name          string
		image         string
		builtDigest   string
		expectedError error
	}{
		{
			name:        "the digest that the bundle was built with",
			image:       drivertest.SucceedImage + imageDigest,
			builtDigest: strings.TrimPrefix(imageDigest, "@"),
		},
		{
			name:          "another digest",
			image:         drivertest.SucceedImage + imageDigest,
			builtDigest:   "sha256:" + strings.Repeat("b", 64),
			expectedError: errdefs.ErrPrecondition,
		},
		{
			name:          "a tag",
			image:         drivertest.SucceedImage,
			expectedError: errdefs.ErrInvalid,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("local")
			dockerEngine.images[drivertest.SucceedImage] = dockerEngine.images[drivertest.SucceedImage+imageDigest]
			operation := newOperation(testCase.image)
			operation.Bundle = bytes.Replace(operation.Bundle, []byte(`"image":"db:1.0.0"`), []byte(`"image":"db:1.0.0","contentDigest":"`+testCase.builtDigest+`"`), 1)

			err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation)

			if !errors.Is(err, testCase.expectedError) {
				t.Errorf("expected %v, got %v", testCase.expectedError, err)
			}
			hasContainer := len(dockerEngine.containers) > 0
			mustHaveContainer := testCase.expectedError == nil
			if hasContainer != mustHaveContainer {
				t.Errorf("expected a container %t, got %t", mustHaveContainer, hasContainer)
			}
		})
	}
}

// No registry may have an image that nemo loaded: it is never pulled.
func TestStartWithLoadedImage(t *testing.T) {
	const imageName = "api" + imageDigest
	loadedImage := "sha256:" + strings.Repeat("c", 64)
	operation := newOperation(imageName)
	operation.LoadedImage = loadedImage

	t.Run("on the target", func(t *testing.T) {
		dockerEngine := newFakeDocker("local")
		dockerEngine.images[loadedImage] = func(*fakeContainer, <-chan struct{}) int { return 0 }

		if err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation); err != nil {
			t.Fatal(err)
		}

		containerImage := getOnlyContainer(t, dockerEngine).createOptions.Config.Image
		if containerImage != loadedImage {
			t.Errorf("expected the image %s, got %s", loadedImage, containerImage)
		}
	})

	t.Run("gone from the target", func(t *testing.T) {
		dockerEngine := newFakeDocker("local")

		err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation)

		if !errors.Is(err, errdefs.ErrNotFound) {
			t.Fatalf("expected not found, got %v", err)
		}
		if !strings.Contains(err.Error(), "image "+imageName+" is no longer on the target") {
			t.Errorf("expected an error with the name of the missing image, got %v", err)
		}
		if len(dockerEngine.registryLogins) > 0 {
			t.Errorf("expected no pull of the image")
		}
	})
}

// A private image is pulled with the login that docker login keeps for its
// registry, in the configuration of Docker or behind a credential helper, and
// with no other login.
func TestStartPullsWithRegistryLogin(t *testing.T) {
	configureRegistryLogins(t)
	testCases := []struct {
		name             string
		image            string
		expectedUsername string
	}{
		{
			name:             "login in the configuration",
			image:            "registry.example.com/shop/database-installer:1.0.0",
			expectedUsername: "shop",
		},
		{
			name:             "Docker Hub",
			image:            "docker.io/library/database-installer:1.0.0",
			expectedUsername: "hub",
		},
		{
			name:             "login behind a credential helper",
			image:            "private.example.com/shop/database-installer:1.0.0",
			expectedUsername: "helped",
		},
		{
			name:             "no login",
			image:            "registry.example.net/shop/database-installer:1.0.0",
			expectedUsername: "",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("local")

			err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), newOperation(testCase.image+imageDigest))

			if err == nil {
				t.Fatal("expected an error for an image that no registry has, got none")
			}
			if len(dockerEngine.registryLogins) != 1 {
				t.Fatalf("expected one pull, got %d", len(dockerEngine.registryLogins))
			}
			registryLogin := &registry.AuthConfig{}
			if dockerEngine.registryLogins[0] != "" {
				registryLogin, err = authconfig.Decode(dockerEngine.registryLogins[0])
				if err != nil {
					t.Fatal(err)
				}
			}
			if registryLogin.Username != testCase.expectedUsername {
				t.Errorf("expected the login of %q, got %q", testCase.expectedUsername, registryLogin.Username)
			}
			hasPassword := registryLogin.Password != ""
			mustHavePassword := testCase.expectedUsername != ""
			if hasPassword != mustHavePassword {
				t.Errorf("expected a password %t, got %t", mustHavePassword, hasPassword)
			}
		})
	}
}

// configureRegistryLogins gives the test a Docker configuration of its own, with
// two logins in its file and one behind a credential helper.
func configureRegistryLogins(t *testing.T) {
	t.Helper()
	shopLogin := base64.StdEncoding.EncodeToString([]byte("shop:s3cret"))
	hubLogin := base64.StdEncoding.EncodeToString([]byte("hub:t0ken"))
	dockerConfig := `{
		"auths": {
			"registry.example.com": {"auth": "` + shopLogin + `"},
			"https://index.docker.io/v1/": {"auth": "` + hubLogin + `"}
		},
		"credHelpers": {"private.example.com": "nemo-test"}
	}`
	credentialHelper := `#!/bin/sh
echo '{"ServerURL": "private.example.com", "Username": "helped", "Secret": "k3pt"}'`
	credentialHelperName := "docker-credential-nemo-test"
	if runtime.GOOS == "windows" {
		credentialHelper = `@echo {"ServerURL": "private.example.com", "Username": "helped", "Secret": "k3pt"}`
		credentialHelperName += ".bat"
	}

	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "config.json"), []byte(dockerConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, credentialHelperName), []byte(credentialHelper), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_CONFIG", directory)
	// The library of docker reads DOCKER_CONFIG once.
	previousDirectory := config.Dir()
	config.SetDir(directory)
	t.Cleanup(func() { config.SetDir(previousDirectory) })
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The socket of the target gives all the rights on it: an installer gets it when
// nemo gives it the access, whatever way nemo itself takes, and none of nemo's
// keys.
func TestStartWithAccess(t *testing.T) {
	testCases := []struct {
		name              string
		endpoint          *target.Endpoint
		expectedSocket    string
		expectedVariables []string
	}{
		{
			name:              "no access",
			expectedVariables: []string{},
		},
		{
			name: "tcp",
			endpoint: &target.Endpoint{
				Host: "tcp://vm1:2376",
				CA:   []byte("ca"),
				Cert: []byte("cert"),
				Key:  []byte("key"),
			},
			expectedSocket:    target.DockerSocket,
			expectedVariables: []string{"DOCKER_HOST=unix:///var/run/docker.sock"},
		},
		{
			name:              "ssh",
			endpoint:          &target.Endpoint{Host: "ssh://core@vm1"},
			expectedSocket:    target.DockerSocket,
			expectedVariables: []string{"DOCKER_HOST=unix:///var/run/docker.sock"},
		},
		{
			name:              "local socket",
			endpoint:          &target.Endpoint{Host: "unix:///Users/me/.docker/run/docker.sock"},
			expectedSocket:    target.DockerSocket,
			expectedVariables: []string{"DOCKER_HOST=unix:///var/run/docker.sock"},
		},
		{
			name: "socket given by the manifest",
			endpoint: &target.Endpoint{
				Host:   "tcp://vm1:2376",
				Socket: "/run/user/1000/docker.sock",
			},
			expectedSocket:    "/run/user/1000/docker.sock",
			expectedVariables: []string{"DOCKER_HOST=unix:///var/run/docker.sock"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("local")
			operation := newOperation(drivertest.SucceedImage + imageDigest)
			endpoint := target.Endpoint{}
			if testCase.endpoint != nil {
				endpoint = *testCase.endpoint
				operation.Access = new(target.NewDockerAccess(endpoint))
			}

			if err := docker.New(endpoint, dockerEngine).Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}

			createOptions := getOnlyContainer(t, dockerEngine).createOptions
			if createOptions.HostConfig.Privileged || len(createOptions.HostConfig.Binds) > 0 {
				t.Errorf("expected no privilege for the installer, got %+v", createOptions.HostConfig)
			}
			var expectedMounts []mount.Mount
			if testCase.expectedSocket != "" {
				expectedMounts = []mount.Mount{
					{
						Type:   mount.TypeBind,
						Source: testCase.expectedSocket,
						Target: target.DockerSocket,
					},
				}
			}
			if !slices.Equal(createOptions.HostConfig.Mounts, expectedMounts) {
				t.Errorf("expected the mounts %+v, got %+v", expectedMounts, createOptions.HostConfig.Mounts)
			}
			if !slices.Equal(createOptions.Config.Env, testCase.expectedVariables) {
				t.Errorf("expected the variables %q, got %q", testCase.expectedVariables, createOptions.Config.Env)
			}
		})
	}
}

func TestStartPrivilegedBundle(t *testing.T) {
	dockerEngine := newFakeDocker("local")
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	operation.Bundle = []byte(`{"schemaVersion":"1.2.0","name":"database","version":"1.0.0",` +
		`"invocationImages":[{"imageType":"docker","image":"db:1.0.0"}],` +
		`"requiredExtensions":["io.cnab.docker"],"custom":{"io.cnab.docker":{"privileged":true}}}`)

	if err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	if !getOnlyContainer(t, dockerEngine).createOptions.HostConfig.Privileged {
		t.Error("expected a privileged container for a bundle that asks for it")
	}
}
