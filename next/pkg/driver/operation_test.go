package driver_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	builtDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// Two runs that would modify an installation at once have the same name.
func TestRunObjectName(t *testing.T) {
	testCases := []struct {
		name          string
		run           string
		modifies      bool
		previousRunID string
		expectedName  string
	}{
		{
			name:         "a run that modifies",
			run:          "01A",
			modifies:     true,
			expectedName: "nemo-run.shop.api.c70dc4d2bf67",
		},
		{
			name:         "another run that modifies",
			run:          "01B",
			modifies:     true,
			expectedName: "nemo-run.shop.api.c70dc4d2bf67",
		},
		{
			name:          "a run that modifies after a previous one",
			run:           "01B",
			modifies:      true,
			previousRunID: "01A",
			expectedName:  "nemo-run.shop.api.c70dc4d2bf67.01A",
		},
		{
			name:         "a run that modifies nothing",
			run:          "01C",
			expectedName: "nemo-run.shop.api.01C",
		},
		{
			name:          "a run that modifies nothing after a previous one",
			run:           "01D",
			previousRunID: "01A",
			expectedName:  "nemo-run.shop.api.01D",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			operation := driver.Operation{
				RunReference: driver.RunReference{
					Stack:        "shop",
					Installation: "api",
					RunID:        testCase.run,
					Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
				},
				Modifies:      testCase.modifies,
				PreviousRunID: testCase.previousRunID,
			}
			if runObjectName := operation.RunObjectName(); runObjectName != testCase.expectedName {
				t.Errorf("expected %s, got %s", testCase.expectedName, runObjectName)
			}
		})
	}
}

// An installer is given every secret of its installation: only the image that the
// bundle was built with may run.
func TestParseBundle(t *testing.T) {
	testCases := []struct {
		name          string
		image         string
		loadedImage   string
		bundleDigest  string
		expectedError error
	}{
		{
			name:         "the digest that the bundle was built with",
			image:        "mirror.example.com/api@" + builtDigest,
			bundleDigest: builtDigest,
		},
		{
			name:  "a digest, and none in the bundle",
			image: "mirror.example.com/api@" + builtDigest,
		},
		{
			name:          "another digest",
			image:         "mirror.example.com/api@" + otherDigest,
			bundleDigest:  builtDigest,
			expectedError: errdefs.ErrPrecondition,
		},
		{
			name:          "a tag",
			image:         "mirror.example.com/api:1.4.0",
			expectedError: errdefs.ErrInvalid,
		},
		{
			name:          "an invalid name",
			image:         "mirror.example.com/API@" + builtDigest,
			expectedError: errdefs.ErrInvalid,
		},
		{
			name:        "loaded under the same name",
			image:       "api@" + builtDigest,
			loadedImage: "api@" + builtDigest,
		},
		{
			name:        "loaded under another name",
			image:       "api@" + builtDigest,
			loadedImage: "mirror.example.com/api@" + builtDigest,
		},
		{
			name:        "loaded, by its image ID",
			image:       "api@" + builtDigest,
			loadedImage: "sha256:" + strings.Repeat("c", 64),
		},
		{
			name:          "loaded with another digest",
			image:         "api@" + builtDigest,
			loadedImage:   "api@" + otherDigest,
			expectedError: errdefs.ErrInvalid,
		},
		{
			// A tag may be given to another image than the one that nemo loaded.
			name:          "loaded under a tag",
			image:         "api@" + builtDigest,
			loadedImage:   "api:nemo-aaaa",
			expectedError: errdefs.ErrInvalid,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			operation := driver.Operation{
				Image:       testCase.image,
				LoadedImage: testCase.loadedImage,
				Bundle:      []byte(`{"schemaVersion":"1.2.0","name":"api","version":"1.4.0","invocationImages":[{"imageType":"docker","image":"api:1.4.0","contentDigest":"` + testCase.bundleDigest + `"}]}`),
			}
			bundle, err := operation.ParseBundle()
			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected %v, got %v", testCase.expectedError, err)
			}
			if err == nil && bundle.Name != "api" {
				t.Errorf("expected the bundle api, got %q", bundle.Name)
			}
		})
	}
}

// The installers that are in the field read these names. An input of the
// operation wins over what the access to the target gives.
func TestBuildInputs(t *testing.T) {
	operation := driver.Operation{
		Bundle: []byte(`{"name":"api"}`),
		Access: &target.Access{
			Environment: map[string]string{
				"DOCKER_HOST":       "tcp://vm1:2376",
				"DOCKER_TLS_VERIFY": "1",
				"REGION":            "from the access",
			},
			Files: map[string][]byte{
				target.CertificatesPath + "/ca.pem":  []byte("the target's"),
				target.CertificatesPath + "/key.pem": []byte("the target's"),
			},
		},
		Environment: map[string]string{
			"CNAB_ACTION": "upgrade",
			"REGION":      "gra",
		},
		Files: map[string][]byte{
			target.CertificatesPath + "/key.pem": []byte("the operation's"),
			"/cnab/app/tfvars":                   []byte("a = 1"),
			"/cnab/bundle.json":                  []byte("{}"),
		},
	}

	environment, files, err := operation.BuildInputs(14)
	if err != nil {
		t.Fatal(err)
	}

	expectedEnvironment := map[string]string{
		"CNAB_ACTION":       "upgrade",
		"DOCKER_HOST":       "tcp://vm1:2376",
		"DOCKER_TLS_VERIFY": "1",
		"REGION":            "gra",
	}
	if !maps.Equal(environment, expectedEnvironment) {
		t.Errorf("expected the environment %q, got %q", expectedEnvironment, environment)
	}
	expectedFiles := map[string]string{
		target.CertificatesPath + "/ca.pem":  "the target's",
		target.CertificatesPath + "/key.pem": "the operation's",
		"/cnab/app/tfvars":                   "a = 1",
		"/cnab/bundle.json":                  `{"name":"api"}`,
	}
	fileTexts := map[string]string{}
	for filePath, content := range files {
		fileTexts[filePath] = string(content)
	}
	if !maps.Equal(fileTexts, expectedFiles) {
		t.Errorf("expected the files %q, got %q", expectedFiles, fileTexts)
	}

	if target.DockerSocket != "/var/run/docker.sock" {
		t.Errorf("expected /var/run/docker.sock, got %s", target.DockerSocket)
	}
}

func TestBuildInputsWithLargeValue(t *testing.T) {
	operation := driver.Operation{
		Environment: map[string]string{"STATE": strings.Repeat("x", 101)},
	}

	if _, _, err := operation.BuildInputs(101); err != nil {
		t.Errorf("expected a value of the largest size to be accepted, got %v", err)
	}

	_, _, err := operation.BuildInputs(100)
	if !errors.Is(err, errdefs.ErrUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
	expectedError := "environment variable STATE has more than 100 bytes: the bundle must take this input as a file"
	if err.Error() != expectedError {
		t.Errorf("expected %q, got %q", expectedError, err)
	}
}
