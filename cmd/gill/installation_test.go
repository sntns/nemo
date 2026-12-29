//go:build integration

package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/operation"
	"github.com/sntns/nemo/internal/runner"
	"github.com/sntns/nemo/pkg/contract"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/source"
	"github.com/sntns/nemo/pkg/status"
	"github.com/sntns/nemo/pkg/target"
)

// testInstallation is an installation of a stack, of a bundle that nemo built.
type testInstallation struct {
	stack       *testStack
	name        string
	bundleName  string
	composeYAML string
	// parameters and credentials are given in variables of these names. The credentials
	// are those of an install and of an upgrade.
	parameters  map[string]string
	credentials map[string]string
	outputs     map[string]string
	// stackNetworks and stackVolumes are those that nemo made.
	stackNetworks []string
	stackVolumes  []string
	forceRecreate bool
	volumeTypes   map[string]target.VolumeType
	// imageAddresses are where the images of the bundle were copied.
	imageAddresses map[string]string
	// keychain has the logins of the person who runs nemo.
	keychain authn.Keychain
	// withoutNemo runs gill as another runtime does: it is not given what nemo alone
	// gives.
	withoutNemo bool
}

func (stack *testStack) newInstallation(installationName, composeYAML string) *testInstallation {
	return &testInstallation{
		stack:         stack,
		name:          installationName,
		bundleName:    installationName,
		composeYAML:   composeYAML,
		parameters:    map[string]string{},
		stackNetworks: []string{stack.getDefaultNetworkName()},
		keychain:      authn.DefaultKeychain,
	}
}

// buildBundle returns the bundle.json.
func (installation *testInstallation) buildBundle() []byte {
	installation.stack.t.Helper()
	gillImage, err := loadGillImage()
	if err != nil {
		installation.stack.t.Fatal(err)
	}
	gillRepository, gillDigest, _ := strings.Cut(gillImage, "@")
	var composeDocument map[string]any
	if err := yaml.Unmarshal([]byte(installation.composeYAML), &composeDocument); err != nil {
		installation.stack.t.Fatal(err)
	}

	parameterVariables := map[string]string{
		contract.ParameterOrchestrator: "NEMO_ORCHESTRATOR",
		contract.ParameterNetworks:     "NEMO_NETWORKS",
		contract.ParameterVolumes:      "NEMO_VOLUMES",
		contract.ParameterVolumeTypes:  "NEMO_VOLUME_TYPES",
		contract.ParameterTimeout:      "NEMO_TIMEOUT",
		contract.ParameterRegistryAuth: "NEMO_REGISTRY_AUTH",
	}
	for parameterName := range installation.parameters {
		if parameterVariables[parameterName] == "" {
			parameterVariables[parameterName] = parameterName
		}
	}
	parameters := map[string]any{}
	for parameterName, variableName := range parameterVariables {
		parameters[parameterName] = map[string]any{
			"definition":  "text",
			"destination": map[string]any{"env": variableName},
		}
	}
	credentials := map[string]any{}
	for credentialName := range installation.credentials {
		credentials[credentialName] = map[string]any{
			"env":      credentialName,
			"required": true,
			"applyTo":  []string{"install", "upgrade"},
		}
	}
	images := map[string]any{}
	for imageName := range installation.imageAddresses {
		images[fmt.Sprintf("image-%d", len(images))] = map[string]any{
			"imageType": "docker",
			"image":     imageName,
		}
	}
	custom := map[string]any{
		contract.VersionKey: contract.Version,
		contract.ComposeKey: map[string]any{
			"schemaVersion": "1.0.0",
			"compose": []any{
				map[string]any{
					"name":   "compose.yaml",
					"config": composeDocument,
				},
			},
		},
		"io.cnab.docker": map[string]any{},
	}
	outputs := map[string]any{}
	outputValues := map[string]any{}
	for outputName, outputValue := range installation.outputs {
		outputs[outputName] = map[string]any{
			"definition": "text",
			"path":       "/cnab/app/outputs/" + outputName,
			"applyTo":    []string{"install", "upgrade"},
		}
		outputValues[outputName] = map[string]any{"value": outputValue}
	}
	if len(outputValues) > 0 {
		custom["io.nemo.outputs"] = outputValues
	}

	bundleJSON, err := json.Marshal(map[string]any{
		"schemaVersion": "1.2.0",
		"name":          installation.bundleName,
		"version":       "1.0.0",
		"invocationImages": []any{
			map[string]any{
				"imageType":     "docker",
				"image":         gillRepository + ":latest",
				"contentDigest": gillDigest,
			},
		},
		"actions": map[string]any{
			status.Action: map[string]any{},
			"validate":    map[string]any{},
		},
		"definitions": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"images":             images,
		"parameters":         parameters,
		"credentials":        credentials,
		"outputs":            outputs,
		"requiredExtensions": []string{"io.cnab.docker"},
		"custom":             custom,
	})
	if err != nil {
		installation.stack.t.Fatal(err)
	}
	return bundleJSON
}

// buildOperation returns what nemo runs for an action.
func (installation *testInstallation) buildOperation(action string) driver.Operation {
	installation.stack.t.Helper()
	stack := installation.stack
	repository := "registry.example.com/" + installation.bundleName
	bundle, err := load.DecodeBundle("docker://"+repository+":1.0.0", repository, "sha256:aa", installation.buildBundle())
	if err != nil {
		stack.t.Fatal(err)
	}
	bundle.Images = installation.imageAddresses

	declaredInstallation := manifest.Installation{
		Name:       installation.name,
		Parameters: map[string]manifest.Value{},
	}
	for parameterName, value := range installation.parameters {
		declaredInstallation.Parameters[parameterName] = manifest.Value{Literal: value}
	}
	for credentialName, value := range installation.credentials {
		declaredInstallation.Credentials = append(declaredInstallation.Credentials, manifest.Credential{
			Name:   credentialName,
			Source: manifest.Source{Key: "value", Value: value},
		})
	}
	stackManifest := &manifest.Manifest{
		Name:          stack.name,
		Installations: []manifest.Installation{declaredInstallation},
	}
	stackManifest.Target.Orchestrator = stack.orchestratorName
	stackManifest.Target.Volumes = installation.volumeTypes

	resolver := inputs.Resolver{
		Manifest: stackManifest,
		Sources:  source.Func(func(_, value string) (string, error) { return value, nil }),
	}
	builder := operation.Builder{
		Manifest: stackManifest,
		TargetID: target.Identity{Kind: stack.orchestratorName, ID: "test"},
		Events:   stack.eventBus,
		Keychain: installation.keychain,
		Access: func() (target.Access, error) {
			return target.NewDockerAccess(target.Endpoint{}), nil
		},
		NewRunID: func() string {
			stack.runCount++
			return fmt.Sprintf("01RUN%d", stack.runCount)
		},
		PreviousRunIDs: map[string]string{},
	}
	loadedInstallation := load.Installation{
		ManifestInstallation: declaredInstallation,
		Bundle: load.RenderedBundle{
			Bundle: bundle,
			BundleResources: load.BundleResources{
				InstallerSettings: contract.InstallerSettings{
					StackNetworks: installation.stackNetworks,
					StackVolumes:  installation.stackVolumes,
				},
			},
		},
	}

	var builtOperation driver.Operation
	if action == status.Action {
		builtOperation, err = builder.BuildCustomOperation(stack.t.Context(), resolver, nil, loadedInstallation, action)
		if err != nil {
			stack.t.Fatal(err)
		}
	} else {
		resolvedInputs, err := resolver.ResolveInputs(nil, loadedInstallation, action)
		if err != nil {
			stack.t.Fatal(err)
		}
		builtOperation, err = builder.BuildOperation(stack.t.Context(), resolvedInputs, installation.forceRecreate)
		if err != nil {
			stack.t.Fatal(err)
		}
	}
	builtOperation.LoadedImage = getImageID(builtOperation.Image)
	if installation.withoutNemo {
		delete(builtOperation.Environment, contract.VersionEnv)
		delete(builtOperation.Files, contract.InstallerSettingsPath)
	}
	return builtOperation
}

// run runs an action as nemo does, and returns how it ended.
func (installation *testInstallation) run(action string) runner.Result {
	installation.stack.t.Helper()
	return installation.runWithContext(context.Background(), action)
}

func (installation *testInstallation) runWithContext(ctx context.Context, action string) runner.Result {
	installation.stack.t.Helper()
	builtOperation := installation.buildOperation(action)
	nemoRunner := runner.Runner{
		Driver: installation.stack.dockerDriver,
		Events: installation.stack.eventBus,
	}
	result, err := nemoRunner.Run(ctx, builtOperation, true, nil)
	if err != nil {
		installation.stack.t.Fatal(err)
	}
	nemoRunner.RemoveRunObject(context.Background(), builtOperation.RunReference)
	return result
}

// mustRun runs an action that has to end well, and says whether it changed something.
func (installation *testInstallation) mustRun(action string) (hasChanged bool) {
	installation.stack.t.Helper()
	result := installation.run(action)
	if result.Code != 0 {
		installation.stack.t.Fatalf("expected %s to end well, got %s: %s\n%s", action, result.Message, result.Reason, installation.stack.formatEvents())
	}
	return !result.Unchanged
}

// checkFailure runs an action that has to fail, for a reason that has a text.
func (installation *testInstallation) checkFailure(action, expectedReason string) {
	installation.stack.t.Helper()
	result := installation.run(action)
	// Swarm cancels the start of a task that it updates, and may take this for a failure of
	// the task. The next task says why the service fails.
	if strings.Contains(result.Reason, "Canceled: context canceled") {
		result = installation.run(action)
	}
	if result.Status != records.Failed {
		installation.stack.t.Errorf("expected %s to fail, got %+v\n%s", action, result, installation.stack.formatEvents())
	}
	if !strings.Contains(result.Reason, expectedReason) {
		installation.stack.t.Errorf("expected %s to fail with %q, got %q\n%s", action, expectedReason, result.Reason, installation.stack.formatEvents())
	}
}

// runUntilEvent runs an action, stops it as nemo does at a ^C once an event has a text, and
// returns how it ended.
func (installation *testInstallation) runUntilEvent(action, eventText string) runner.Result {
	installation.stack.t.Helper()
	formerLength := len(installation.stack.formatEvents())
	ctx, cancel := context.WithCancel(installation.stack.t.Context())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			newEvents := installation.stack.formatEvents()[formerLength:]
			if strings.Contains(newEvents, eventText) {
				cancel()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	result := installation.runWithContext(ctx, action)
	if result.Status != records.Canceled {
		installation.stack.t.Fatalf("expected %s to be stopped, got %+v", action, result)
	}
	return result
}

// readStatus returns what io.cnab.status answers: the state, then a line for each component
// that has something to say.
func (installation *testInstallation) readStatus() string {
	installation.stack.t.Helper()
	result := installation.run(status.Action)
	if result.Code != 0 {
		installation.stack.t.Fatalf("expected the status to be read, got %s: %s", result.Message, result.Reason)
	}
	report, err := status.Parse(result.Outputs[status.Output])
	if err != nil {
		installation.stack.t.Fatal(err)
	}
	return strings.Join(report.FormatLines(), "\n")
}

func (installation *testInstallation) checkStatus(expectedStatus string) {
	installation.stack.t.Helper()
	if foundStatus := installation.readStatus(); foundStatus != expectedStatus {
		installation.stack.t.Errorf("expected the status %q, got %q", expectedStatus, foundStatus)
	}
}
