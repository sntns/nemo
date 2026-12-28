package build_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/build"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/contract"
	"github.com/sntns/nemo/pkg/errdefs"
)

const apiComposeFile = `
version: "3.9"
x-nemo-bundle:
  name: api
  version: 1.4.0
  description: The API of the shop
  license: Apache-2.0
  keywords: [shop]
  maintainers: [{name: Shop, email: shop@example.com}]
  dependencies:
    requires:
      db:
        bundle: registry.example.com/shop/database
        version: {ranges: [">=16 <17"], prereleases: true}
  outputs:
    url:
      description: Where it answers
      value: https://${DOMAIN}/${PREFIX:-}
    admin-token: {value: "${ADMIN_TOKEN}", sensitive: true}
    ca: {value: ""}
  parameters:
    database-url: {source: {dependency: db, output: url}}
services:
  server:
    image: api-server:dev
    environment:
      DATABASE_URL: ${DATABASE_URL}
      LOG_LEVEL: ${LOG_LEVEL:-info}
      WORKERS: ${WORKERS:?how many}
    ports: ["${PORT}:80"]
    deploy: {replicas: "${REPLICAS:-2}"}
    volumes: ["uploads:/uploads"]
    secrets: [api-key]
    configs: [settings, banner]
  jobs:
    image: api-server:dev
    command: [jobs]
  cache:
    image: redis:7
volumes:
  uploads:
    x-nemo-volume: {type: data, options: ["uid=999"]}
secrets:
  api-key: {environment: API_KEY}
configs:
  settings: {environment: SETTINGS_JSON}
  banner: {content: "Welcome to ${SHOP_NAME}"}
`

// The bundle is checked as the engine reads it.
func TestBuild(t *testing.T) {
	loadedBundle, err := buildAndLoad(t, []string{"api-server:dev", "redis:7"}, apiComposeFile)
	if err != nil {
		t.Fatal(err)
	}
	document := loadedBundle.Document

	t.Run("metadata", func(t *testing.T) {
		if document.Name != "api" || loadedBundle.Version != "1.4.0" {
			t.Errorf("expected api 1.4.0, got %s %s", document.Name, loadedBundle.Version)
		}
		if document.License != "Apache-2.0" || document.Maintainers[0].Email != "shop@example.com" {
			t.Errorf("expected the license Apache-2.0 and the maintainer shop@example.com, got %s and %v", document.License, document.Maintainers)
		}
		if !loadedBundle.IsBuiltByNemo() || !loadedBundle.MustAccessTarget() || !loadedBundle.IsDockerRequired() || !loadedBundle.HasStatusAction() {
			t.Errorf("expected a bundle that nemo built, got %+v", loadedBundle)
		}
		if err := document.CheckRequiredExtensions(); err != nil {
			t.Error(err)
		}
	})

	t.Run("reserved parameters", func(t *testing.T) {
		for _, name := range contract.ReservedParameters {
			parameter, isDeclared := document.Parameters[name]
			if !isDeclared || !loadedBundle.IsReservedInput(name) {
				t.Errorf("expected %s to be a reserved parameter, got %+v", name, parameter)
			}
			mustBeSensitive := name == contract.ParameterRegistryAuth
			if document.IsSensitiveParameter(name) != mustBeSensitive {
				t.Errorf("expected %s to be sensitive: %t, got %t", name, mustBeSensitive, !mustBeSensitive)
			}
		}
	})

	t.Run("parameters", func(t *testing.T) {
		// Each is its variable, its default, and whether it is required.
		parameters := map[string]string{}
		for name, parameter := range document.Parameters {
			if loadedBundle.IsReservedInput(name) {
				continue
			}
			defaultValue := document.Definitions[parameter.Definition].Default
			parameters[name] = fmt.Sprint(parameter.Destination.EnvironmentVariable, " ", defaultValue, " ", parameter.Required)
		}
		expectedParameters := map[string]string{
			"domain":        "DOMAIN <nil> false",
			"prefix":        "PREFIX <nil> false",
			"admin-token":   "ADMIN_TOKEN <nil> false",
			"database-url":  "DATABASE_URL <nil> false",
			"log-level":     "LOG_LEVEL info false",
			"workers":       "WORKERS <nil> true",
			"port":          "PORT <nil> false",
			"replicas":      "REPLICAS 2 false",
			"nemo-timeout":  "NEMO_TIMEOUT 5m false",
			"settings-json": "SETTINGS_JSON <nil> false",
			"shop-name":     "SHOP_NAME <nil> false",
		}
		if !maps.Equal(parameters, expectedParameters) {
			t.Errorf("expected the parameters %v, got %v", expectedParameters, parameters)
		}
	})

	t.Run("parameter sources", func(t *testing.T) {
		dependency, output, ok := (*document.ParameterSources)["database-url"].FindDependencyOutput()
		if !ok || dependency != "db" || output != "url" {
			t.Errorf("expected database-url to come from the output url of db, got the output %s of %s", output, dependency)
		}
	})

	t.Run("credentials", func(t *testing.T) {
		if len(document.Credentials) != 2 {
			t.Errorf("expected two credentials, got %+v", document.Credentials)
		}
		apiKey := document.Credentials["api-key"]
		if apiKey.EnvironmentVariable != "API_KEY" || !apiKey.Required || !slices.Equal(apiKey.ApplyTo, []string{"install", "upgrade"}) {
			t.Errorf("expected api-key to be required by install and upgrade, got %+v", apiKey)
		}
		overrideSecrets := document.Credentials["nemo-credentials"]
		if overrideSecrets.EnvironmentVariable != "NEMO_CREDENTIALS" || overrideSecrets.Required || !loadedBundle.IsReservedInput("nemo-credentials") {
			t.Errorf("expected nemo-credentials to be an optional reserved credential, got %+v", overrideSecrets)
		}
	})

	t.Run("outputs", func(t *testing.T) {
		expectedPaths := map[string]string{
			"url":         "/cnab/app/outputs/url",
			"admin-token": "/cnab/app/outputs/admin-token",
			"ca":          "/cnab/app/outputs/ca",
		}
		upgradePaths := loadedBundle.ListOutputPaths("upgrade")
		if !maps.Equal(upgradePaths, expectedPaths) {
			t.Errorf("expected an upgrade to write %v, got %v", expectedPaths, upgradePaths)
		}
		uninstallPaths := loadedBundle.ListOutputPaths("uninstall")
		if len(uninstallPaths) != 0 {
			t.Errorf("expected an uninstall to write no output, got %v", uninstallPaths)
		}
		statusPaths := loadedBundle.ListOutputPaths("io.cnab.status")
		if !maps.Equal(statusPaths, map[string]string{"status": "/cnab/app/outputs/status"}) {
			t.Errorf("expected a status action to write only the status, got %v", statusPaths)
		}
		if loadedBundle.IsModifyingAction("io.cnab.status") {
			t.Error("expected a status action that modifies nothing")
		}

		tokenDefinition := document.Definitions[document.Outputs["admin-token"].Definition]
		if tokenDefinition.WriteOnly == nil || !*tokenDefinition.WriteOnly {
			t.Error("expected admin-token to be sensitive")
		}
		urlDefinition := document.Definitions[document.Outputs["url"].Definition]
		if urlDefinition.WriteOnly != nil {
			t.Error("expected url not to be sensitive")
		}

		outputValues := *document.OutputValues
		if len(outputValues) != 3 || outputValues["url"].Value != "https://${DOMAIN}/${PREFIX:-}" || outputValues["ca"].Value != "" {
			t.Errorf("expected the values of three outputs for gill, got %v", outputValues)
		}
	})

	t.Run("dependencies", func(t *testing.T) {
		database := document.Dependencies.Requires["db"]
		if database.Bundle != "registry.example.com/shop/database" {
			t.Errorf("expected the dependency registry.example.com/shop/database, got %+v", database)
		}
		if err := database.CheckVersion("16.2.0"); err != nil {
			t.Errorf("expected 16.2.0 to be allowed, got %v", err)
		}
		if err := database.CheckVersion("17.0.0"); err == nil {
			t.Error("expected 17.0.0 to be refused")
		}
	})

	t.Run("images", func(t *testing.T) {
		installerImage := document.InvocationImages[0]
		if loadedBundle.InstallerImage() == "" || installerImage.Image != "registry.example.com/gill:2.0.0" || installerImage.Digest == "" {
			t.Errorf("expected the installer registry.example.com/gill:2.0.0 with its digest, got %+v", installerImage)
		}
		if len(document.Images) != 2 {
			t.Errorf("expected two images, got %+v", document.Images)
		}
		serverImage := document.Images["api-server"]
		if serverImage.Image != "api-server:dev" || serverImage.Digest == "" || serverImage.Size != 512 {
			t.Errorf("expected api-server:dev with its digest and its size, got %+v", serverImage)
		}
		if serverImage.Digest == document.Images["redis"].Digest {
			t.Errorf("expected different digests for api-server and redis, got %s for both", serverImage.Digest)
		}
	})

	t.Run("compose file", func(t *testing.T) {
		config := document.Compose.Documents[0].Config
		if config[build.MetadataKey] != nil || config["version"] != nil {
			t.Errorf("expected a compose document without x-nemo-bundle and without version, got %v", config)
		}
		uploads := config["volumes"].(map[string]any)["uploads"].(map[string]any)
		if uploads["x-nemo-volume"].(map[string]any)["type"] != "data" {
			t.Errorf("expected the volume type data, got %v", uploads)
		}
		server := config["services"].(map[string]any)["server"].(map[string]any)
		if server["ports"].([]any)[0] != "${PORT}:80" {
			t.Errorf("expected the variable PORT in the ports, got %v", server["ports"])
		}
	})
}

// Files are merged in their order, and gill merges them again.
func TestBuildSeveralFiles(t *testing.T) {
	const firstFile = "services: {web: {image: 'web:0'}}"
	const secondFile = "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: 'web:1'}, sidecar: {image: 'sidecar:1'}}"

	loadedBundle, err := buildAndLoad(t, []string{"web:1", "sidecar:1"}, firstFile, secondFile)
	if err != nil {
		t.Fatal(err)
	}
	documents := loadedBundle.Document.Compose.Documents
	if len(documents) != 2 || documents[1].Name != "compose-1.yaml" {
		t.Errorf("expected two compose documents, got %+v", documents)
	}
	if len(loadedBundle.Document.Images) != 2 {
		t.Errorf("expected two images, got %+v", loadedBundle.Document.Images)
	}
	if loadedBundle.Document.Outputs["status"].Path == "" {
		t.Errorf("expected the output status, got %+v", loadedBundle.Document.Outputs)
	}
}

func TestBuildVersion(t *testing.T) {
	for givenVersion, expectedVersion := range map[string]string{
		"":      "0.1.0",
		"1.4.1": "1.4.1",
	} {
		builtBundle, err := build.Build(t.Context(), build.Request{
			Files:          writeComposeFiles(t, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}"),
			Version:        givenVersion,
			Images:         map[string]string{"web": "web:1"},
			InstallerImage: "oci:build/gill.oci:2.0.0",
		}, resolveFakeImage)
		if err != nil {
			t.Errorf("%q: %v", givenVersion, err)
			continue
		}
		if builtBundle.Version != expectedVersion {
			t.Errorf("%q: expected the version %s, got %s", givenVersion, expectedVersion, builtBundle.Version)
		}
		imageNames := slices.Sorted(maps.Keys(builtBundle.Images))
		if !slices.Equal(imageNames, []string{"gill:2.0.0", "web"}) {
			t.Errorf("expected the images gill:2.0.0 and web, got %v", builtBundle.Images)
		}
	}
}

// CNAB wants a tag on the name of the installer, and docker takes latest for one
// that has none.
func TestBuildInstallerName(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	for installer, expectedName := range map[string]string{
		"docker://ghcr.io/sntns/gill:2.0.0":     "ghcr.io/sntns/gill:2.0.0",
		"docker://localhost:5000/gill":          "localhost:5000/gill:latest",
		"docker://localhost:5000/gill" + digest: "localhost:5000/gill" + digest,
		"oci:build/gill.oci":                    "gill:latest",
		"oci:build/gill.oci:2.0.0":              "gill:2.0.0",
	} {
		builtBundle, err := build.Build(t.Context(), build.Request{
			Files:          writeComposeFiles(t, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}"),
			Images:         map[string]string{"web": "web:1"},
			InstallerImage: installer,
		}, resolveFakeImage)
		if err != nil {
			t.Errorf("%s: %v", installer, err)
			continue
		}
		if builtBundle.Images[expectedName] == "" {
			t.Errorf("%s: expected the image %s, got %v", installer, expectedName, builtBundle.Images)
		}
	}
}

// The digest of a bundle says whether it changed.
func TestBuildGivesTheSameBytesAgain(t *testing.T) {
	request := build.Request{
		Files:          writeComposeFiles(t, apiComposeFile),
		Images:         map[string]string{"api-server:dev": "api", "redis:7": "redis:7"},
		InstallerImage: "gill",
	}
	firstBundle, err := build.Build(t.Context(), request, resolveFakeImage)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		nextBundle, err := build.Build(t.Context(), request, resolveFakeImage)
		if err != nil {
			t.Fatal(err)
		}
		if string(nextBundle.JSON) != string(firstBundle.JSON) {
			t.Fatalf("expected the same bundle.json at each build:\n%s\ngot\n%s", firstBundle.JSON, nextBundle.JSON)
		}
	}
}

// All that is wrong is said at once, each at its place.
func TestBuildRefusesAnInvalidFile(t *testing.T) {
	for name, test := range map[string]struct {
		file           string
		expectedErrors []string
	}{
		"no x-nemo-bundle": {
			file:           "services: {web: {image: web}}",
			expectedErrors: []string{"x-nemo-bundle.name is required"},
		},
		"no version": {
			file:           "x-nemo-bundle: {name: web}\nservices: {web: {image: web}}",
			expectedErrors: []string{"x-nemo-bundle.version: required, unless the version is given with --version"},
		},
		"a version that is none": {
			file:           "x-nemo-bundle: {name: web, version: latest}\nservices: {web: {image: web}}",
			expectedErrors: []string{"'latest' is not a valid bundle version"},
		},
		"an unknown key": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0, colour: red}",
			expectedErrors: []string{`unknown field "colour"`},
		},
		"no YAML": {
			file:           "x-nemo-bundle: [web",
			expectedErrors: []string{"yaml: "},
		},
		"a secret and a config that read files": {
			file: "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nsecrets: {key: {file: key.pem}}\nconfigs: {page: {file: page.html}}",
			expectedErrors: []string{
				"secrets.key.file: not supported, because a bundle does not contain files: use environment",
				"configs.page.file: not supported, because a bundle does not contain files: use content",
			},
		},
		"a secret that reads a file named by a variable": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nsecrets: {key: {file: '${KEY}'}}",
			expectedErrors: []string{"secrets.key.file: not supported, because a bundle does not contain files"},
		},
		"an env_file that may be missing": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, env_file: [{path: .env, required: false}]}}",
			expectedErrors: []string{"services.web.env_file: not supported, because a bundle does not contain files"},
		},
		"an env_file and a label_file named by a variable": {
			file: "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, env_file: '${STAGE}.env', label_file: ['${STAGE}.labels']}}",
			expectedErrors: []string{
				"services.web.env_file: not supported, because a bundle does not contain files: use environment",
				"services.web.label_file: not supported, because a bundle does not contain files: use labels",
			},
		},
		"a service without an image": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, label_file: []}, api: {build: .}}",
			expectedErrors: []string{"services.api.image: required: nemo deploys images, it does not build them"},
		},
		"images that are not given": {
			file: "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}, api: {image: 'api:1'}, other: {image: 'down/api:2'}}",
			expectedErrors: []string{
				"services.api.image: the address of image api:1 is required: give it with --image api:1=docker://REFERENCE or --image api:1=oci:PATH",
				"services.other.image: the address of image down/api:2 is required",
			},
		},
		"a variable of nemo": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nx-more: ${NEMO_PURGE}",
			expectedErrors: []string{"variable NEMO_PURGE: names that start with NEMO_ are reserved for nemo"},
		},
		"a secret of nemo": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nsecrets: {key: {environment: NEMO_CREDENTIALS}}",
			expectedErrors: []string{"secrets.key.environment: variable NEMO_CREDENTIALS: names that start with NEMO_ are reserved"},
		},
		"a variable that a secret also reads": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nx-more: ${DATABASE_PASSWORD}\nsecrets: {key: {environment: DATABASE_PASSWORD}}",
			expectedErrors: []string{"variable DATABASE_PASSWORD: secret key reads it, so it is a credential, which only reaches the services as a file: read the file of the secret instead"},
		},
		"an output with a variable that a secret reads": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0, outputs: {url: {value: 'db://${DATABASE_PASSWORD}'}}}\nservices: {web: {image: web}}\nsecrets: {key: {environment: DATABASE_PASSWORD}}",
			expectedErrors: []string{"variable DATABASE_PASSWORD: secret key reads it"},
		},
		"an image with a variable": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: 'web:${TAG:-latest}'}}",
			expectedErrors: []string{"services.web.image: web:${TAG:-latest} has a variable, but a bundle has the digest of one image: write its name without a variable"},
		},
		"two variables of one parameter": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\nx-more: ${LOG_LEVEL} ${log_level}",
			expectedErrors: []string{"variable log_level: variable LOG_LEVEL already has the parameter name log-level"},
		},
		"outputs": {
			file: `
x-nemo-bundle:
  name: web
  version: 0.1.0
  outputs: {URL: {value: a}, missing: {}, status: {value: up}}
services: {web: {image: web}}
`,
			expectedErrors: []string{
				"x-nemo-bundle.outputs.URL: invalid name: use lowercase letters",
				"x-nemo-bundle.outputs.missing: value is required, but it can be empty",
				"x-nemo-bundle.outputs.status: reserved for the output of the action io.cnab.status",
			},
		},
		"parameters": {
			file: `
x-nemo-bundle:
  name: web
  version: 0.1.0
  dependencies: {requires: {db: {bundle: shop/database}}}
  parameters:
    a: {source: {dependency: db, output: url}}
    b: {source: {dependency: db}}
    c: {source: {dependency: cache, output: url}}
x-more: ${B} ${C}
services: {web: {image: web}}
`,
			expectedErrors: []string{
				"x-nemo-bundle.parameters.a: no variable of the compose files has this parameter",
				"x-nemo-bundle.parameters.b.source: dependency and output are required",
				"x-nemo-bundle.parameters.c.source.dependency: cache is not in dependencies.requires",
			},
		},
		"a default of the wrong type": {
			file:           "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, deploy: {replicas: '${REPLICAS:-two}'}}}",
			expectedErrors: []string{"replicas"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := buildAndLoad(t, []string{"web"}, test.file)
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected errdefs.ErrInvalid, got %v", err)
			}
			for _, expectedError := range test.expectedErrors {
				if !strings.Contains(err.Error(), expectedError) {
					t.Errorf("expected the error %q, got %v", expectedError, err)
				}
			}
		})
	}
}

func TestBuildRefusesTwoMetadataBlocks(t *testing.T) {
	const file = "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web}}\n"
	_, err := buildAndLoad(t, []string{"web"}, file, file)
	if err == nil || !strings.Contains(err.Error(), "both have x-nemo-bundle") {
		t.Errorf("expected an error about x-nemo-bundle in both files, got %v", err)
	}
}

func TestBuildRefusesAnInvalidImage(t *testing.T) {
	for name, test := range map[string]struct {
		serviceImage  string
		images        map[string]string
		installer     string
		expectedError string
	}{
		"an image that no service has": {
			serviceImage:  "web",
			images:        map[string]string{"web": "web:1", "wbe": "web:1"},
			expectedError: "image wbe: not used by any service",
		},
		"an image that is not there": {
			serviceImage:  "web",
			images:        map[string]string{"web": "down/web:1"},
			expectedError: "services.web.image: down/web:1: no such image",
		},
		"an installer that is not there": {
			serviceImage:  "web",
			images:        map[string]string{"web": "web:1"},
			installer:     "docker://down/gill",
			expectedError: "installer: docker://down/gill: no such image",
		},
		"an installer that has the name of the image of a service": {
			serviceImage:  "web:1",
			images:        map[string]string{"web:1": "docker://mirror/web:1"},
			installer:     "web:1",
			expectedError: "installer: image web:1 is mirror/web:1@",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := build.Build(t.Context(), build.Request{
				Files:          writeComposeFiles(t, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: '"+test.serviceImage+"'}}\n"),
				Images:         test.images,
				InstallerImage: test.installer,
			}, resolveFakeImage)
			if err == nil || !strings.Contains(err.Error(), test.expectedError) {
				t.Errorf("expected the error %q, got %v", test.expectedError, err)
			}
		})
	}
}

func TestBuildReportsAMissingInstallerOnce(t *testing.T) {
	_, err := build.Build(t.Context(), build.Request{
		Files:          writeComposeFiles(t, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: 'down/gill:1'}}\n"),
		Images:         map[string]string{"down/gill:1": "docker://mirror/gill:1"},
		InstallerImage: "docker://down/gill:1",
	}, resolveFakeImage)
	const expectedError = "installer: docker://down/gill:1: no such image"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
}

// The other file would be read here, and would not be where gill reads the bundle.
func TestBuildRefusesAFileThatReadsAnother(t *testing.T) {
	for name, test := range map[string]struct {
		file          string
		expectedError string
	}{
		"include": {
			file:          "include: ['not-there.yaml']\nservices: {web: {image: web}}",
			expectedError: "include: not supported, because a bundle does not contain files: give each file with -f",
		},
		"extends": {
			file:          "services: {web: {extends: {file: 'not-there.yaml', service: base}}}",
			expectedError: "services.web.extends.file: not supported, because a bundle does not contain files: give each file with -f",
		},
		"extends, with an image of its own": {
			file:          "services: {web: {image: web}, more: {image: web, extends: {file: 'not-there.yaml', service: base}}}",
			expectedError: "services.more.extends.file",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := buildAndLoad(t, []string{"web"}, "x-nemo-bundle: {name: web, version: 0.1.0}\n"+test.file)
			if err == nil || !strings.Contains(err.Error(), test.expectedError) {
				t.Errorf("expected the error %q, got %v", test.expectedError, err)
			}
		})
	}

	t.Run("extends, of a service of the same file", func(t *testing.T) {
		_, err := buildAndLoad(t, []string{"web"}, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {base: {image: web}, web: {extends: base}}")
		if err != nil {
			t.Error(err)
		}
	})
}

// A value that needs a variable is checked when the bundle runs.
func TestBuildAcceptsAValueThatNeedsAVariable(t *testing.T) {
	for _, service := range []string{
		"ports: ['${PORT}:80'], deploy: {replicas: '${REPLICAS}'}",
		"ports: ['${PORT:-8080}:80']",
		"healthcheck: {interval: '${EVERY}', test: [CMD, 'true']}",
	} {
		_, err := buildAndLoad(t, []string{"web"}, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, "+service+"}}")
		if err != nil {
			t.Errorf("%s: %v", service, err)
		}
	}
}

// Compose ignores a key without a value.
func TestBuildAcceptsAVolumeWithoutAValue(t *testing.T) {
	const file = `
x-nemo-bundle: {name: db, version: 1.0.0}
services:
  db: {image: "db:1", volumes: ["data:/data"]}
volumes:
  data:
`
	if _, err := buildAndLoad(t, []string{"db:1"}, file); err != nil {
		t.Error(err)
	}
}

// compose fills a variable at each place with the default of that place, and a
// parameter has one default for all.
func TestBuildParameterDefault(t *testing.T) {
	const severalDefaultsError = "variable X: several default values, but a parameter can only have one: 1, 2"
	for environment, test := range map[string]struct {
		expectedDefault string
		expectedError   string
	}{
		"{A: '${X:-1}', B: '${X:-1}', C: '${X}'}": {expectedDefault: "1"},
		"{A: '${X:-1}/$${X:-2}/${Y:-${X:-1}}'}":   {expectedDefault: "1"},
		"{A: '${X:-http://${HOST}}'}":             {expectedDefault: "<nil>"},
		"{A: '${X:-}'}":                           {expectedDefault: "<nil>"},
		"{A: '${X:-1}/${X:-2}'}":                  {expectedError: severalDefaultsError},
		"{A: '${Y:-${X:-1}}/${X:-2}'}":            {expectedError: severalDefaultsError},
		"{A: '${X:-1}', B: '${X:-2}'}":            {expectedError: severalDefaultsError},
	} {
		loadedBundle, err := buildAndLoad(t, []string{"web"}, "x-nemo-bundle: {name: web, version: 0.1.0}\nservices: {web: {image: web, environment: "+environment+"}}")
		if test.expectedError != "" {
			if err == nil || err.Error() != test.expectedError {
				t.Errorf("%s: expected the error %q, got %v", environment, test.expectedError, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", environment, err)
			continue
		}
		defaultValue := fmt.Sprint(loadedBundle.Document.Definitions["x"].Default)
		if defaultValue != test.expectedDefault {
			t.Errorf("%s: expected the default value %s, got %s", environment, test.expectedDefault, defaultValue)
		}
	}
}

// buildAndLoad builds a bundle of compose files, whose images are all at
// registry.example.com, and reads it as the engine does.
func buildAndLoad(t *testing.T, images []string, files ...string) (load.Bundle, error) {
	t.Helper()
	imageAddresses := map[string]string{}
	for _, image := range images {
		imageAddresses[image] = "docker://registry.example.com/" + image
	}
	builtBundle, err := build.Build(t.Context(), build.Request{
		Files:          writeComposeFiles(t, files...),
		Images:         imageAddresses,
		InstallerImage: "docker://registry.example.com/gill:2.0.0",
	}, resolveFakeImage)
	if err != nil {
		return load.Bundle{}, err
	}

	repository := "registry.example.com/shop/" + builtBundle.Name
	loadedBundle, err := load.DecodeBundle("docker://"+repository+":"+builtBundle.Version, repository, "sha256:aa", builtBundle.JSON)
	if err != nil {
		t.Fatalf("expected a bundle that the engine can load, got %v\n%s", err, builtBundle.JSON)
	}
	return loadedBundle, nil
}

func writeComposeFiles(t *testing.T, files ...string) []string {
	t.Helper()
	var paths []string
	for i, file := range files {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("compose-%d.yaml", i))
		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

// resolveFakeImage finds every image, but those of an address that has "down".
func resolveFakeImage(_ context.Context, address string) (bundle.ImageDescriptor, error) {
	if strings.Contains(address, "down") {
		return bundle.ImageDescriptor{}, errdefs.Errorf(errdefs.ErrNotFound, "%s: no such image", address)
	}
	digest := fmt.Sprintf("sha256:%064x", len(address))
	name, _, _ := strings.Cut(strings.TrimPrefix(address, "docker://"), "@")
	return bundle.ImageDescriptor{
		Address:   name + "@" + digest,
		Digest:    digest,
		Size:      512,
		MediaType: "application/vnd.oci.image.index.v1+json",
	}, nil
}
