package installer_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/status"
)

const webCompose = `{"services": {"web": {"image": "nginx:1.27"}}}`

// testContainer is the container of an installer: what is in it, and what gill
// wrote.
type testContainer struct {
	action       string
	installation string
	compose      string
	parameters   []string
	credentials  []string
	images       string
	urlOutput    string
	environment  map[string]string
	files        map[string]string

	deployer     fakeDeployer
	writtenFiles map[string]string
	events       event.Recorder
}

// fakeDeployer keeps what it was given.
type fakeDeployer struct {
	installer.Deployer
	calls   []string
	project *installer.Project
	events  event.Sink
	// stepStatus is how the step of its service ends, if it tells one.
	stepStatus event.Status
}

func (f *fakeDeployer) emitStep() {
	if f.stepStatus != "" {
		f.events.Emit(event.Event{
			Kind:     event.Step,
			Resource: "service:web",
			Status:   f.stepStatus,
		})
	}
}

func (f *fakeDeployer) Validate(project *installer.Project) error {
	f.calls = append(f.calls, "validate")
	return project.Validate()
}

func (f *fakeDeployer) Install(_ context.Context, project *installer.Project) error {
	f.calls = append(f.calls, "install")
	f.project = project
	f.emitStep()
	return nil
}

func (f *fakeDeployer) Uninstall(_ context.Context, project *installer.Project) error {
	f.calls = append(f.calls, "uninstall")
	f.project = project
	f.emitStep()
	return nil
}

func (f *fakeDeployer) Status(_ context.Context, project *installer.Project) (status.Report, error) {
	f.calls = append(f.calls, "status")
	f.project = project
	f.emitStep()
	return status.Report{Status: status.Pending}, nil
}

func (f *fakeDeployer) Close() error {
	f.calls = append(f.calls, "close")
	return nil
}

// buildBundle returns the bundle.json of the container. A parameter and a
// credential are in the variable that has their name.
func (c *testContainer) buildBundle(t *testing.T) []byte {
	t.Helper()
	formatVariableName := func(name string) string {
		return strings.ReplaceAll(strings.ToUpper(name), "-", "_")
	}

	nemoParameters := []string{
		contract.ParameterOrchestrator,
		contract.ParameterTimeout,
		contract.ParameterNetworks,
		contract.ParameterVolumes,
		contract.ParameterVolumeTypes,
		contract.ParameterRegistryAuth,
		"nemo-override",
	}
	parameters := map[string]any{}
	for _, name := range slices.Concat(c.parameters, nemoParameters) {
		parameters[name] = map[string]any{
			"definition":  "text",
			"destination": map[string]any{"env": formatVariableName(name)},
		}
	}
	credentials := map[string]any{}
	for _, name := range slices.Concat(c.credentials, []string{"nemo-credentials"}) {
		credentials[name] = map[string]any{
			"env":     formatVariableName(name),
			"applyTo": []string{"install", "upgrade"},
		}
	}
	custom := map[string]any{
		contract.VersionKey: contract.Version,
		contract.ComposeKey: map[string]any{
			"schemaVersion": "1.0.0",
			"compose": []any{
				map[string]any{"config": json.RawMessage(cmp.Or(c.compose, webCompose))},
			},
		},
	}
	document := map[string]any{
		"schemaVersion": "1.2.0",
		"name":          "nginx",
		"version":       "1.4.0",
		"invocationImages": []any{
			map[string]any{"imageType": "docker", "image": "gill:dev"},
		},
		"definitions": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"parameters":  parameters,
		"credentials": credentials,
		"custom":      custom,
	}
	if c.images != "" {
		document["images"] = json.RawMessage(c.images)
	}
	if c.urlOutput != "" {
		document["outputs"] = map[string]any{
			"url": map[string]any{
				"definition": "text",
				"path":       "/cnab/app/outputs/url",
				"applyTo":    []string{"install", "upgrade"},
			},
		}
		custom["io.nemo.outputs"] = map[string]any{
			"url": map[string]any{"value": c.urlOutput},
		}
	}

	content, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// run performs the action of the container.
func (c *testContainer) run(t *testing.T) (hasChange bool, err error) {
	t.Helper()
	files := fstest.MapFS{
		"cnab/bundle.json": {Data: c.buildBundle(t)},
	}
	for path, content := range c.files {
		files[strings.TrimPrefix(path, "/")] = &fstest.MapFile{Data: []byte(content)}
	}
	environment := map[string]string{
		"CNAB_ACTION":            cmp.Or(c.action, "install"),
		"CNAB_INSTALLATION_NAME": cmp.Or(c.installation, "shop/site"),
		"CNAB_REVISION":          "01RUN",
		"NEMO_ORCHESTRATOR":      "fake",
	}
	maps.Copy(environment, c.environment)
	c.writtenFiles = map[string]string{}

	operation, err := installer.ReadOperation(installer.InvocationContainer{
		LookupEnv: func(key string) (string, bool) {
			value, ok := environment[key]
			return value, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			return fs.ReadFile(files, strings.TrimPrefix(path, "/"))
		},
		WriteFile: func(path string, content []byte) error {
			c.writtenFiles[path] = string(content)
			return nil
		},
	})
	if err != nil {
		return false, err
	}
	factories := installer.Factories{
		"fake": func(_ context.Context, cfg installer.Config) (installer.Deployer, error) {
			c.deployer.events = cfg.Events
			return &c.deployer, nil
		},
	}
	return installer.RunOperation(t.Context(), operation, factories, &c.events)
}

// mustRenderProject returns the project that the deployer is given.
func (c *testContainer) mustRenderProject(t *testing.T) *installer.Project {
	t.Helper()
	if _, err := c.run(t); err != nil {
		t.Fatal(err)
	}
	return c.deployer.project
}

func TestRunOperation(t *testing.T) {
	outputFiles := map[string]string{"/cnab/app/outputs/url": "http://eu5"}
	testCases := map[string]struct {
		expectedCalls []string
		expectedFiles map[string]string
	}{
		"install": {
			expectedCalls: []string{"validate", "install", "close"},
			expectedFiles: outputFiles,
		},
		"upgrade": {
			expectedCalls: []string{"validate", "install", "close"},
			expectedFiles: outputFiles,
		},
		"uninstall": {
			expectedCalls: []string{"uninstall", "close"},
			expectedFiles: map[string]string{},
		},
		"validate": {
			expectedCalls: []string{"validate", "close"},
			expectedFiles: map[string]string{},
		},
		status.Action: {
			expectedCalls: []string{"status", "close"},
			expectedFiles: map[string]string{"/cnab/app/outputs/status": `{"status":"Pending"}`},
		},
	}
	for action, testCase := range testCases {
		t.Run(action, func(t *testing.T) {
			container := &testContainer{
				action:      action,
				parameters:  []string{"region"},
				environment: map[string]string{"REGION": "eu5"},
				urlOutput:   "http://${REGION}",
			}
			if _, err := container.run(t); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(container.deployer.calls, testCase.expectedCalls) {
				t.Errorf("expected the calls %v, got %v", testCase.expectedCalls, container.deployer.calls)
			}
			if !maps.Equal(container.writtenFiles, testCase.expectedFiles) {
				t.Errorf("expected the files %v, got %v", testCase.expectedFiles, container.writtenFiles)
			}
		})
	}

	t.Run("another action", func(t *testing.T) {
		container := &testContainer{action: "backup"}
		if _, err := container.run(t); !errors.Is(err, errdefs.ErrUnsupported) {
			t.Errorf("expected %v, got %v", errdefs.ErrUnsupported, err)
		}
	})
}

// RunOperation reports a change if one of its steps ended as Done.
func TestRunOperationChanged(t *testing.T) {
	testCases := map[event.Status]bool{
		"":              false,
		event.Working:   false,
		event.Unchanged: false,
		event.Done:      true,
	}
	for stepStatus, expectedChanged := range testCases {
		t.Run("step "+string(stepStatus), func(t *testing.T) {
			container := &testContainer{deployer: fakeDeployer{stepStatus: stepStatus}}
			hasChange, err := container.run(t)
			if err != nil {
				t.Fatal(err)
			}
			if hasChange != expectedChanged {
				t.Errorf("expected changed: %t, got %t", expectedChanged, hasChange)
			}
		})
	}
}

// These are refused before the target is touched.
func TestRunOperationErrors(t *testing.T) {
	testCases := map[string]struct {
		container     *testContainer
		expectedError string
	}{
		"no action": {
			container:     &testContainer{environment: map[string]string{"CNAB_ACTION": ""}},
			expectedError: "CNAB_ACTION is not set",
		},
		"no installation": {
			container:     &testContainer{environment: map[string]string{"CNAB_INSTALLATION_NAME": ""}},
			expectedError: "CNAB_INSTALLATION_NAME is not set",
		},
		"no orchestrator": {
			container:     &testContainer{environment: map[string]string{"NEMO_ORCHESTRATOR": ""}},
			expectedError: "parameter nemo-orchestrator is required",
		},
		"an unknown orchestrator": {
			container:     &testContainer{environment: map[string]string{"NEMO_ORCHESTRATOR": "nomad"}},
			expectedError: "unknown orchestrator nomad: this version of nemo has fake",
		},
		"a timeout that is no duration": {
			container:     &testContainer{environment: map[string]string{"NEMO_TIMEOUT": "soon"}},
			expectedError: "parameter nemo-timeout: soon is not a",
		},
		"logins that are no map": {
			container:     &testContainer{environment: map[string]string{"NEMO_REGISTRY_AUTH": `{"ghcr.io": "s3cret"}`}},
			expectedError: "nemo-registry-auth is not a JSON object",
		},
		"services that need each other": {
			container:     &testContainer{compose: `{"services": {"a": {"image": "a", "depends_on": ["b"]}, "b": {"image": "b", "depends_on": ["a"]}}}`},
			expectedError: "dependency cycle detected: a -> b -> a",
		},
		"a config of an unknown variable": {
			container:     &testContainer{compose: `{"services": {}, "configs": {"region": {"environment": "REGION"}}}`},
			expectedError: "configs.region: variable REGION has no value",
		},
		"a secret of an unknown variable": {
			container:     &testContainer{compose: `{"services": {}, "secrets": {"token": {"environment": "TOKEN"}}}`},
			expectedError: "secrets.token: variable TOKEN has no value",
		},
		"a config of a file that is not there": {
			container:     &testContainer{compose: `{"services": {}, "configs": {"page": {"file": "/cnab/app/page.html"}}}`},
			expectedError: "configs.page: reading /cnab/app/page.html",
		},
		"a secret of a file that is not there": {
			container:     &testContainer{compose: `{"services": {}, "secrets": {"key": {"file": "/cnab/app/key.pem"}}}`},
			expectedError: "secrets.key: reading /cnab/app/key.pem",
		},
		"an override of an image": {
			container:     &testContainer{environment: map[string]string{"NEMO_OVERRIDE": "services: {web: {image: nginx:2}}"}},
			expectedError: "an override cannot change the images",
		},
		"an image to build": {
			container:     &testContainer{compose: `{"services": {"web": {"build": "."}}}`},
			expectedError: "services.web.build: not supported",
		},
		"a healthy service without a healthcheck": {
			container:     &testContainer{compose: `{"services": {"a": {"image": "a", "depends_on": {"b": {"condition": "service_healthy"}}}, "b": {"image": "b"}}}`},
			expectedError: "service_healthy needs a healthcheck on b",
		},
		"a completed service that is no job": {
			container:     &testContainer{compose: `{"services": {"a": {"image": "a", "depends_on": {"b": {"condition": "service_completed_successfully"}}}, "b": {"image": "b"}}}`},
			expectedError: "needs a job: give b deploy.mode",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			_, err := testCase.container.run(t)
			if err == nil || !strings.Contains(err.Error(), testCase.expectedError) {
				t.Fatalf("expected the error %q, got %v", testCase.expectedError, err)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("expected no password in the error, got %v", err)
			}
			if slices.Contains(testCase.container.deployer.calls, "install") {
				t.Error("expected no install of the project")
			}
		})
	}
}

// The compose documents take the parameters, and the credentials reach a secret
// alone.
func TestProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("gill reads the paths of a compose file as Linux does")
	}
	container := &testContainer{
		compose: `{
			"services": {
				"web": {
					"image": "nginx:${TAG}",
					"environment": {"REGION": "${REGION}", "TOKEN": "${TOKEN}"},
					"depends_on": ["db"]
				},
				"db": {"image": "postgres:17"}
			},
			"configs": {"region": {"environment": "REGION"}, "page": {"file": "./page.html"}},
			"secrets": {"token": {"environment": "TOKEN"}, "acme": {"environment": "ACME"}}
		}`,
		parameters:  []string{"region", "tag"},
		credentials: []string{"token"},
		environment: map[string]string{
			"REGION":           "eu5",
			"TAG":              "1.27",
			"TOKEN":            "s3cret",
			"NEMO_OVERRIDE":    "services: {web: {labels: {team: site}}}",
			"NEMO_CREDENTIALS": `{"ACME": "k3y"}`,
		},
		files: map[string]string{"/cnab/app/page.html": "hello"},
	}

	project := container.mustRenderProject(t)

	web := project.Compose.Services["web"]
	values := map[string]struct {
		value    string
		expected string
	}{
		"the name of the project":              {project.Compose.Name, "shop"},
		"an image with a parameter":            {web.Image, "nginx:1.27"},
		"a parameter":                          {*web.Environment["REGION"], "eu5"},
		"a credential outside a secret":        {*web.Environment["TOKEN"], ""},
		"a label of the override":              {web.Labels["team"], "site"},
		"a config of a parameter":              {project.Compose.Configs["region"].Content, "eu5"},
		"a config of a file":                   {project.Compose.Configs["page"].Content, "hello"},
		"a secret of a credential":             {project.Compose.Secrets["token"].Content, "s3cret"},
		"a secret of an override's credential": {project.Compose.Secrets["acme"].Content, "k3y"},
	}
	for name, value := range values {
		if value.value != value.expected {
			t.Errorf("%s: expected %q, got %q", name, value.expected, value.value)
		}
	}
	expectedLevels := [][]string{{"db"}, {"web"}}
	if !reflect.DeepEqual(project.ServiceLevels, expectedLevels) {
		t.Errorf("expected the levels %v, got %v", expectedLevels, project.ServiceLevels)
	}
}

// An uninstall reads no content, and io.cnab.status says what it was not given.
func TestIsContentMissing(t *testing.T) {
	for _, action := range []string{"uninstall", status.Action} {
		t.Run(action, func(t *testing.T) {
			container := &testContainer{
				action:      action,
				credentials: []string{"token"},
				compose: `{
					"services": {"web": {"image": "nginx", "secrets": ["token"]}},
					"secrets": {"token": {"environment": "TOKEN"}}
				}`,
			}
			secret := container.mustRenderProject(t).Compose.Secrets["token"]
			if !installer.IsContentMissing(types.FileObjectConfig(secret)) {
				t.Errorf("expected the content of the secret to be missing, got %+v", secret)
			}
		})
	}
}

// Under nemo and Porter an installation is named <stack>/<name>.
func TestInstallationName(t *testing.T) {
	testCases := map[string]map[string]string{
		"shop/site": {labels.Stack: "shop", labels.Installation: "site", labels.Bundle: "nginx"},
		"shop":      {labels.Stack: "shop", labels.Installation: "nginx", labels.Bundle: "nginx"},
		"/site":     {labels.Stack: "site", labels.Installation: "nginx", labels.Bundle: "nginx"},
	}
	for fullName, expectedLabels := range testCases {
		t.Run(fullName, func(t *testing.T) {
			container := &testContainer{installation: fullName}
			project := container.mustRenderProject(t)
			if !maps.Equal(project.Labels(), expectedLabels) {
				t.Errorf("expected the labels %v, got %v", expectedLabels, project.Labels())
			}
			if project.Compose.Name != expectedLabels[labels.Stack] {
				t.Errorf("expected the project %s, got %s", expectedLabels[labels.Stack], project.Compose.Name)
			}
			if project.Revision != "01RUN" || project.Version != "1.4.0" {
				t.Errorf("expected the revision 01RUN and the version 1.4.0, got %+v", project.Installation)
			}
		})
	}
}

func TestServiceImages(t *testing.T) {
	const digest = "sha256:4ff102c5d78d254a6f0da062b3cf39eaf07f01eec0927fd21e219d0af8bc0591"
	const images = `{"nginx": {"imageType": "docker", "image": "docker.io/library/nginx:1.27", "contentDigest": "` + digest + `"}}`
	relocationFiles := map[string]string{
		"/cnab/app/relocation-mapping.json": `{"docker.io/library/nginx:1.27": "mirror.local/nginx@` + digest + `", "gill:dev": "mirror.local/gill"}`,
	}

	t.Run("images that were not copied", func(t *testing.T) {
		container := &testContainer{images: images}
		image := container.mustRenderProject(t).Compose.Services["web"].Image
		if image != "nginx:1.27@"+digest {
			t.Errorf("expected the image at its digest, got %s", image)
		}
	})

	t.Run("images that were copied", func(t *testing.T) {
		container := &testContainer{images: images, files: relocationFiles}
		project := container.mustRenderProject(t)
		if image := project.Compose.Services["web"].Image; image != "mirror.local/nginx@"+digest {
			t.Errorf("expected the copy of the image, got %s", image)
		}
		if project.InvocationImage != "mirror.local/gill" {
			t.Errorf("expected the copy of gill's image, got %s", project.InvocationImage)
		}
	})

	t.Run("an image that the bundle does not declare", func(t *testing.T) {
		container := &testContainer{
			images:  images,
			files:   relocationFiles,
			compose: `{"services": {"cache": {"image": "redis:7"}}}`,
		}
		_, err := container.run(t)
		if err == nil || !strings.Contains(err.Error(), "redis:7 was not copied") {
			t.Errorf("expected an error on redis:7, got %v", err)
		}
	})
}

// What nemo made for the stack is not gill's, by its name on the target.
func TestStackObjects(t *testing.T) {
	container := &testContainer{
		compose: `{
			"services": {"web": {"image": "nginx", "networks": ["default", "own"]}},
			"networks": {"default": {}, "own": {}},
			"volumes": {
				"own": {},
				"named": {"name": "library", "driver_opts": {"size": "1g"}},
				"theirs": {"external": true, "name": "archive"},
				"listed": {"x-nemo-volume": {"type": "none"}},
				"given": {"x-nemo-volume": {"type": "none"}},
				"tuned": {"driver": "nfs", "driver_opts": {"o": "ro"}, "labels": {"team": "shop"}}
			}
		}`,
		files: map[string]string{
			contract.InstallerSettingsPath: `{"stackNetworks": ["shop_default"], "stackVolumes": ["library"], "forceRecreate": true}`,
		},
		environment: map[string]string{
			"NEMO_VOLUMES": `{"given": {"external": true}, "listed": {"name": "photos", "driver": "local"}, "tuned": {"options": {"size": "1g"}, "labels": {"backup": "daily"}}}`,
		},
	}

	project := container.mustRenderProject(t)

	if !bool(project.Compose.Networks["default"].External) || bool(project.Compose.Networks["own"].External) {
		t.Errorf("expected the network default alone to be external, got %+v", project.Compose.Networks)
	}
	expectedStackVolumes := map[string]bool{"named": true, "listed": true, "tuned": true}
	if !maps.Equal(project.StackVolumes, expectedStackVolumes) {
		t.Errorf("expected the stack's volumes %v, got %v", expectedStackVolumes, project.StackVolumes)
	}
	listedVolume := project.Compose.Volumes["listed"]
	if listedVolume.Name != "photos" || listedVolume.Driver != "local" {
		t.Errorf("expected the volume of the manifest, got %+v", listedVolume)
	}
	givenVolume := project.Compose.Volumes["given"]
	if givenVolume.Name != "given" || !bool(givenVolume.External) || len(givenVolume.Extensions) > 0 {
		t.Errorf("expected the external volume given, without a type, got %+v", givenVolume)
	}
	tunedVolume := project.Compose.Volumes["tuned"]
	if !maps.Equal(tunedVolume.Labels, types.Labels{"team": "shop", "backup": "daily"}) {
		t.Errorf("expected the labels of the bundle and of the manifest, got %v", tunedVolume.Labels)
	}
	if tunedVolume.Driver != "nfs" || !maps.Equal(tunedVolume.DriverOpts, types.Options{"o": "ro", "size": "1g"}) {
		t.Errorf("expected the driver of the bundle with the options of the manifest, got %+v", tunedVolume)
	}
	if !project.ForceRecreate {
		t.Error("expected ForceRecreate to be true")
	}
}

func TestStackObjectsWithoutNemo(t *testing.T) {
	container := &testContainer{}
	project := container.mustRenderProject(t)
	if project.Compose.Networks["default"].External {
		t.Error("expected a network that gill creates")
	}
	if project.ForceRecreate {
		t.Error("expected ForceRecreate to be false")
	}
}

func newTypedVolumeContainer(volume string) *testContainer {
	return &testContainer{
		compose: `{"services": {}, "volumes": {"logs": ` + volume + `}}`,
		environment: map[string]string{"NEMO_VOLUME_TYPES": `{
			"data": {
				"driver": "local",
				"options": {"type": "none", "o": "bind{{AppendJoin .Options \",\"}}", "device": "/srv/{{.Stack}}/{{.Name}}"},
				"provision": {"directory": "{{.Stack}}/{{.Name}}", "volume": {"driver": "local", "options": {"device": "/srv"}}}
			},
			"scratch": {}
		}`},
	}
}

func TestVolumeTypes(t *testing.T) {
	t.Run("a type with a directory", func(t *testing.T) {
		container := newTypedVolumeContainer(`{"x-nemo-volume": {"type": "data", "options": ["uid=472"]}}`)
		project := container.mustRenderProject(t)
		volume := project.Compose.Volumes["logs"]
		if volume.Driver != "local" || volume.DriverOpts["o"] != "bind,uid=472" || volume.DriverOpts["device"] != "/srv/shop/logs" {
			t.Errorf("expected the driver and the options of the type, got %+v", volume)
		}
		if directory := project.VolumeProvisions["shop_logs"].Directory; directory != "shop/logs" {
			t.Errorf("expected the directory shop/logs, got %s", directory)
		}
	})

	t.Run("an empty type", func(t *testing.T) {
		container := newTypedVolumeContainer(`{"x-nemo-volume": {"type": "scratch"}}`)
		project := container.mustRenderProject(t)
		if driver := project.Compose.Volumes["logs"].Driver; driver != "" {
			t.Errorf("expected no driver, got %s", driver)
		}
		if len(project.VolumeProvisions) != 0 {
			t.Errorf("expected no directory, got %+v", project.VolumeProvisions)
		}
	})
}

func TestVolumeTypeErrors(t *testing.T) {
	testCases := map[string]struct {
		volume        string
		expectedError string
	}{
		"an unknown type": {
			volume:        `{"x-nemo-volume": {"type": "cold"}}`,
			expectedError: `the target has no volume type "cold" (available types: data, scratch)`,
		},
		"an unknown field": {
			volume:        `{"x-nemo-volume": {"type": "data", "size": "1g"}}`,
			expectedError: `volumes.logs.x-nemo-volume: json: unknown field "size"`,
		},
		"a type and a driver": {
			volume:        `{"driver": "nfs", "x-nemo-volume": {"type": "data"}}`,
			expectedError: "cannot be external or have a driver",
		},
		"a type for an external volume": {
			volume:        `{"external": true, "x-nemo-volume": {"type": "data"}}`,
			expectedError: "cannot be external or have a driver",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			_, err := newTypedVolumeContainer(testCase.volume).run(t)
			if err == nil || !strings.Contains(err.Error(), testCase.expectedError) {
				t.Errorf("expected the error %q, got %v", testCase.expectedError, err)
			}
		})
	}
}

func TestEncodeLogin(t *testing.T) {
	container := &testContainer{
		environment: map[string]string{
			"NEMO_REGISTRY_AUTH": `{"ghcr.io": {"username": "bot", "password": "s3cret"}}`,
		},
	}
	logins := container.mustRenderProject(t).Logins

	login, err := logins.EncodeLogin("ghcr.io/sntns/web:1")
	if err != nil || login == "" {
		t.Errorf("expected the login of ghcr.io, got %q and %v", login, err)
	}
	login, err = logins.EncodeLogin("nginx:1.27")
	if err != nil || login != "" {
		t.Errorf("expected no login for docker.io, got %q and %v", login, err)
	}
}

// A document that does not load installed nothing, or something that another
// had installed: it must not keep what is there for ever.
func TestDocumentThatDoesNotLoad(t *testing.T) {
	const wrongOverride = "services: {web: {enviroment: {A: b}}}"

	t.Run("uninstall", func(t *testing.T) {
		container := &testContainer{
			action:      "uninstall",
			environment: map[string]string{"NEMO_OVERRIDE": wrongOverride},
		}
		project := container.mustRenderProject(t)
		if project.Stack != "shop" || project.Name != "site" || project.Compose.Name != "shop" {
			t.Errorf("expected the names of the installation, got %+v", project)
		}
		if !slices.Contains(container.deployer.calls, "uninstall") {
			t.Errorf("expected an uninstall, got the calls %v", container.deployer.calls)
		}
		events := container.events.Events()
		if len(events) == 0 || events[0].Kind != event.Warning || !strings.Contains(events[0].Text, "enviroment") {
			t.Errorf("expected a warning on enviroment, got %v", events)
		}
	})

	t.Run("install", func(t *testing.T) {
		container := &testContainer{environment: map[string]string{"NEMO_OVERRIDE": wrongOverride}}
		if _, err := container.run(t); err == nil {
			t.Error("expected an error")
		}
		if len(container.deployer.calls) > 0 {
			t.Errorf("expected no call, got %v", container.deployer.calls)
		}
	})
}

// nemo accepts a parameter that has several types, and gives gill its text.
func TestParameterOfSeveralTypes(t *testing.T) {
	bundleJSON := strings.Replace(string((&testContainer{
		parameters: []string{"level"},
		compose:    `{"services": {"web": {"image": "nginx:1.27", "environment": {"LEVEL": "${LEVEL}"}}}}`,
	}).buildBundle(t)), `"text":{"type":"string"}`, `"text":{"type":["string","integer"]}`, 1)
	if !strings.Contains(bundleJSON, `["string","integer"]`) {
		t.Fatalf("expected a definition of two types in %s", bundleJSON)
	}
	environment := map[string]string{
		"CNAB_ACTION":            "install",
		"CNAB_INSTALLATION_NAME": "shop/site",
		"NEMO_ORCHESTRATOR":      "fake",
		"LEVEL":                  "3",
	}
	operation, err := installer.ReadOperation(installer.InvocationContainer{
		LookupEnv: func(key string) (string, bool) {
			value, ok := environment[key]
			return value, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			if path == "/cnab/bundle.json" {
				return []byte(bundleJSON), nil
			}
			return nil, fs.ErrNotExist
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if operation.Parameters["level"] != "3" {
		t.Errorf("expected the text 3, got %#v", operation.Parameters["level"])
	}
}

// nemo makes the checks of gill without its container.
func TestValidateOperation(t *testing.T) {
	tests := []struct {
		name          string
		container     *testContainer
		expectedError string
	}{
		{name: "a project that gill deploys", container: &testContainer{}},
		{
			name:          "a service without an image",
			container:     &testContainer{compose: `{"services": {"web": {"build": {"context": "."}}}}`},
			expectedError: "services.web.image: required: nemo deploys images, it does not build them\nservices.web.build: not supported: nemo deploys images, it does not build them",
		},
		{
			name: "a value that compose refuses",
			container: &testContainer{
				parameters:  []string{"replicas"},
				environment: map[string]string{"REPLICAS": "many"},
				compose:     `{"services": {"web": {"image": "nginx:1.27", "deploy": {"replicas": "${REPLICAS}"}}}}`,
			},
			expectedError: "many",
		},
		{
			name:          "a timeout that is no duration",
			container:     &testContainer{environment: map[string]string{"NEMO_TIMEOUT": "soon"}},
			expectedError: "parameter nemo-timeout: soon is not a valid duration",
		},
		{
			name:          "another orchestrator",
			container:     &testContainer{environment: map[string]string{"NEMO_ORCHESTRATOR": "nomad"}},
			expectedError: "unknown orchestrator nomad: this version of nemo has fake",
		},
		{
			name: "a secret without a value",
			container: &testContainer{
				credentials: []string{"token"},
				compose:     `{"services": {"web": {"image": "nginx:1.27", "secrets": ["token"]}}, "secrets": {"token": {"environment": "TOKEN"}}}`,
			},
			expectedError: "secrets.token: variable TOKEN has no value",
		},
		{
			name: "files that are in the image of the installer",
			container: &testContainer{compose: `{
				"services": {"web": {"image": "nginx:1.27", "configs": ["site"], "secrets": ["key"]}},
				"configs": {"site": {"file": "/cnab/app/site.conf"}},
				"secrets": {"key": {"file": "/cnab/app/key.pem"}}}`},
		},
		{
			name:      "variables that are in the image of the installer",
			container: &testContainer{compose: `{"services": {"web": {"image": "nginx:1.27", "env_file": ["/cnab/app/web.env"]}}}`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bundleJSON := tc.container.buildBundle(t)
			environment := map[string]string{
				"CNAB_ACTION":            "install",
				"CNAB_INSTALLATION_NAME": "shop/site",
				"NEMO_ORCHESTRATOR":      "fake",
			}
			maps.Copy(environment, tc.container.environment)
			operation, err := installer.ReadOperation(installer.InvocationContainer{
				LookupEnv: func(key string) (string, bool) {
					value, ok := environment[key]
					return value, ok
				},
				ReadFile: func(path string) ([]byte, error) {
					if path == "/cnab/bundle.json" {
						return bundleJSON, nil
					}
					return nil, fs.ErrNotExist
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			err = installer.ValidateOperation(t.Context(), operation, installer.ProjectValidators{
				"fake": (*installer.Project).Validate,
			})

			if tc.expectedError == "" && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if tc.expectedError != "" && (err == nil || !strings.Contains(err.Error(), tc.expectedError)) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}
