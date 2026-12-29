package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/internal/store"
	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/file"
	"github.com/sntns/nemo/pkg/records/memory"
	"github.com/sntns/nemo/pkg/target"
)

// An escape sequence controls the terminal that prints it: it can hide a line, or change what
// a person believes that nemo does. Whoever writes the records, a registry, a target or an
// installer can put one in a text that nemo prints.
const (
	escape         = "\x1b"
	textWithEscape = "\x1b[31mred"
)

// fillWithEscapes sets every text of a value to textWithEscape, at any depth up to 10. It
// also gives every pointer, slice and map one element.
func fillWithEscapes(value reflect.Value, depth int) {
	if depth > 10 {
		return
	}
	switch value.Kind() {
	case reflect.String:
		value.SetString(textWithEscape)
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		fillWithEscapes(value.Elem(), depth+1)
	case reflect.Struct:
		for i := range value.NumField() {
			if value.Field(i).CanSet() {
				fillWithEscapes(value.Field(i), depth+1)
			}
		}
	case reflect.Slice:
		if value.Type() == reflect.TypeFor[json.RawMessage]() {
			value.SetBytes([]byte(`{}`))
			return
		}
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		fillWithEscapes(value.Index(0), depth+1)
	case reflect.Map:
		mapKey := reflect.New(value.Type().Key()).Elem()
		mapValue := reflect.New(value.Type().Elem()).Elem()
		fillWithEscapes(mapKey, depth+1)
		fillWithEscapes(mapValue, depth+1)
		value.Set(reflect.MakeMap(value.Type()))
		value.SetMapIndex(mapKey, mapValue)
	}
}

// checkNoEscapeSequence checks that no text of the JSON of a value has an escape sequence. name is what
// the errors call the value.
func checkNoEscapeSequence(t *testing.T, name string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	checkDecodedValue(t, name, decoded)
}

func checkDecodedValue(t *testing.T, path string, decoded any) {
	t.Helper()
	switch decoded := decoded.(type) {
	case string:
		if strings.Contains(decoded, escape) {
			t.Errorf("%s: expected no escape sequence, got %q", path, decoded)
		}
	case []any:
		for _, element := range decoded {
			checkDecodedValue(t, path+"[]", element)
		}
	case map[string]any:
		for key, element := range decoded {
			checkDecodedValue(t, path+" key", key)
			checkDecodedValue(t, path+"."+key, element)
		}
	}
}

// A field that is added to the plan is checked too.
func TestSanitizeEveryTextOfAPlan(t *testing.T) {
	filledPlan := &plan.Plan{}
	fillWithEscapes(reflect.ValueOf(filledPlan).Elem(), 0)
	checkNoEscapeSequence(t, "plan", sanitizeValue(filledPlan))
}

// escapingServiceOrchestrator is an orchestrator that has one service, with an escape
// sequence in each of its texts.
type escapingServiceOrchestrator struct {
	*orchestratortest.FakeOrchestrator
}

func (escapingServiceOrchestrator) ListServices(context.Context) ([]orchestrator.Service, error) {
	services := make([]orchestrator.Service, 1)
	fillWithEscapes(reflect.ValueOf(services).Index(0), 0)
	return services, nil
}

// replaceRecordedNames gives valid names to the installations and the targets, and valid
// addresses to the bundles, because records.Decode refuses the others.
func replaceRecordedNames(stackRecords *records.StackRecords) {
	k2x9 := records.TargetID{Kind: "swarm", ID: "k2x9"}
	p7q1 := records.TargetID{Kind: "swarm", ID: "p7q1"}
	rename := func(installations map[string]*records.Installation, targetID records.TargetID) map[string]*records.Installation {
		renamedInstallations := map[string]*records.Installation{}
		for _, installation := range installations {
			installation.LastAppliedRun.Target = targetID
			installation.PendingRun.Target = targetID
			for _, recordedBundle := range []*records.BundleRef{&installation.Bundle, &installation.PendingRun.Bundle} {
				recordedBundle.Address = "docker://registry.example.com/shop/api:1.4.0"
				recordedBundle.Repository = "registry.example.com/shop/api"
			}
			for i := range installation.Runs {
				installation.Runs[i].Target = targetID
			}
			renamedInstallations["api"] = installation
		}
		return renamedInstallations
	}
	stackRecords.Installations = rename(stackRecords.Installations, k2x9)
	for _, otherTargetRecords := range stackRecords.OtherTargets {
		otherTargetRecords.Installations = rename(otherTargetRecords.Installations, p7q1)
		stackRecords.OtherTargets = map[string]*records.TargetRecords{p7q1.String(): otherTargetRecords}
	}
	for _, address := range stackRecords.Addresses {
		stackRecords.Addresses = map[string]target.Address{k2x9.String(): address}
	}
}

// A field that is added to the records is checked too.
func TestSanitizeEveryTextOfTheRecords(t *testing.T) {
	// Given records with an escape sequence in each of their texts
	world := newFakeWorld(t)
	recordsStore := memory.New(nil)
	filledRecords := &records.StackRecords{}
	fillWithEscapes(reflect.ValueOf(filledRecords).Elem(), 0)
	replaceRecordedNames(filledRecords)
	recorder := store.NewRecorder(store.NewStackRecordsStore(recordsStore, "shop", textWithEscape, nil), filledRecords, 10, time.Now)
	if err := recorder.Update(t.Context(), func(*records.StackRecords) {}); err != nil {
		t.Fatal(err)
	}
	stack := Stack{Manifest: decodeManifest(t, manifestWithoutAPI), Records: recordsStore}

	t.Run("records", func(t *testing.T) {
		stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
		if err != nil {
			t.Fatal(err)
		}
		installations := []*records.Installation{}
		for _, installation := range stackRecords.Installations {
			installations = append(installations, installation)
		}
		for _, otherTargetRecords := range stackRecords.OtherTargets {
			for _, installation := range otherTargetRecords.Installations {
				installations = append(installations, installation)
			}
		}
		if len(installations) == 0 {
			t.Fatal("expected installations in the records")
		}
		for _, installation := range installations {
			// An output is returned byte for byte: a front end that prints it sanitizes it.
			for outputName, output := range installation.Outputs {
				if *output.Value != textWithEscape {
					t.Errorf("output %q: expected %q, got %q", outputName, textWithEscape, *output.Value)
				}
			}
			// It is the same for the inputs, which are left out of the check below.
			installation.Outputs = nil
			installation.Inputs.Parameters = nil
			installation.Inputs.Credentials = nil
			installation.PendingRun.Inputs.Parameters = nil
			installation.PendingRun.Inputs.Credentials = nil
		}
		checkNoEscapeSequence(t, "records", stackRecords)
	})

	t.Run("status from the records", func(t *testing.T) {
		report, err := world.engine.GetStatus(t.Context(), stack, StatusOptions{})
		if err != nil {
			t.Fatal(err)
		}
		checkNoEscapeSequence(t, "status", report)
	})

	t.Run("status from the services of the target", func(t *testing.T) {
		world.wrapOrchestrator(func(opened *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
			return escapingServiceOrchestrator{FakeOrchestrator: opened}
		})
		stackWithoutRecords := Stack{Manifest: stack.Manifest, Records: memory.New(nil)}
		report, err := world.engine.GetStatus(t.Context(), stackWithoutRecords, StatusOptions{})
		if err != nil {
			t.Fatal(err)
		}
		checkNoEscapeSequence(t, "status", report)
	})
}

// An installation that left the manifest is planned from the records alone: its name, its
// repository and its version are in the plan, or in the error that refuses it.
func TestPlanUpSanitizesARecordedInstallation(t *testing.T) {
	const legacyJSON = `{
		"schemaVersion": "1.2.0", "name": "legacy", "version": "1.0.0",
		"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/legacy:1.0.0-installer"}]
	}`
	legacyDigest := "sha256:" + strings.Repeat("c", 64)
	tests := []struct {
		name             string
		installationName string
		repository       string
		version          string
	}{
		{
			name:             "version",
			installationName: "legacy",
			repository:       "registry.example.com/shop/legacy",
			version:          "1.0.0\x1b]0;owned\x07\x1b[2J",
		},
		{
			name:             "name and repository",
			installationName: "\x1b[31mghost",
			repository:       "ghcr.io/x/ghost\x1b]8;;https://attacker.example\x07",
			version:          "1",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a recorded installation with escape sequences
			world := newFakeWorld(t)
			shop := Stack{Manifest: decodeManifest(t, shopManifest)}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
				stackRecords.Bundles[legacyDigest] = []byte(legacyJSON)
				stackRecords.Installations[tc.installationName] = &records.Installation{
					Installed: true,
					Bundle: records.BundleRef{
						Address:    "docker://" + tc.repository + ":1.0.0",
						Repository: tc.repository,
						Version:    tc.version,
						Digest:     legacyDigest,
					},
					LastAppliedRun: records.Run{
						ID:     "01OLD",
						Action: "install",
						Status: records.Succeeded,
						Target: testTargetID,
					},
				}
			})

			// When an up is planned
			upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})

			// Then no text that leaves the engine has one
			if err != nil && strings.Contains(err.Error(), escape) {
				t.Errorf("expected no escape sequence in the error, got %q", err)
			}
			checkNoEscapeSequence(t, "plan", upPlan)
			for _, emittedEvent := range world.events.Events() {
				if strings.Contains(emittedEvent.Text, escape) {
					t.Errorf("expected no escape sequence in the text of an event, got %q", emittedEvent.Text)
				}
				if strings.Contains(emittedEvent.NodeID, escape) {
					t.Errorf("expected no escape sequence in the node of an event, got %q", emittedEvent.NodeID)
				}
			}
		})
	}
}

// failingBundleSource is a registry whose errors have an escape sequence.
type failingBundleSource struct {
	bundle.Source
}

func (failingBundleSource) Pull(context.Context, string, string) (bundle.PulledBundle, error) {
	return bundle.PulledBundle{}, errors.New(textWithEscape + " registry")
}

func (failingBundleSource) ResolveImage(context.Context, string) (bundle.ImageDescriptor, error) {
	return bundle.ImageDescriptor{}, errors.New(textWithEscape + " registry")
}

func (failingBundleSource) Push(context.Context, []byte, map[string]string, string) (string, error) {
	return "", errors.New(textWithEscape + " registry")
}

func (failingBundleSource) Copy(context.Context, string, string) (string, error) {
	return "", errors.New(textWithEscape + " registry")
}

func (failingBundleSource) ListTags(context.Context, string) ([]string, error) {
	return nil, errors.New(textWithEscape + " registry")
}

// failingOrchestrator creates nothing, with errors that have an escape sequence.
type failingOrchestrator struct {
	*orchestratortest.FakeOrchestrator
}

func (failingOrchestrator) CreateNetwork(context.Context, target.Network) error {
	return errors.New(textWithEscape + " daemon")
}

func (failingOrchestrator) CreateVolume(context.Context, target.Volume) error {
	return errors.New(textWithEscape + " daemon")
}

// failingStore is a store whose errors have an escape sequence.
type failingStore struct{}

func (failingStore) Describe() string {
	return "failing store"
}

func (failingStore) Get(context.Context) ([]byte, error) {
	return nil, errors.New(textWithEscape + " get")
}

func (failingStore) Put(context.Context, []byte) error {
	return errors.New(textWithEscape + " put")
}

func (failingStore) Delete(context.Context) error {
	return errors.New(textWithEscape + " delete")
}

func (failingStore) Lock(context.Context, records.LockInfo) (string, error) {
	return "", errors.New(textWithEscape + " lock")
}

func (failingStore) Unlock(context.Context, string) error {
	return errors.New(textWithEscape + " unlock")
}

// unreadableStore can be locked, and not read.
type unreadableStore struct {
	records.Store
}

func (unreadableStore) Get(context.Context) ([]byte, error) {
	return nil, errors.New(textWithEscape + " store")
}

func TestUpSanitizesTheErrorsOfOthers(t *testing.T) {
	tests := []struct {
		name string
		// breakStack makes the up of a stack fail.
		breakStack    func(world *fakeWorld, stack *Stack)
		expectedError string
	}{
		{
			name: "installer",
			breakStack: func(world *fakeWorld, _ *Stack) {
				world.failInstallers(textWithEscape + " alert")
			},
			expectedError: "red alert",
		},
		{
			name: "registry",
			breakStack: func(world *fakeWorld, _ *Stack) {
				world.engine.bundleSource = failingBundleSource{}
			},
			expectedError: "red registry",
		},
		{
			name: "target",
			breakStack: func(world *fakeWorld, _ *Stack) {
				world.wrapOrchestrator(func(opened *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
					return failingOrchestrator{FakeOrchestrator: opened}
				})
			},
			expectedError: "red daemon",
		},
		{
			name: "records",
			breakStack: func(_ *fakeWorld, stack *Stack) {
				stack.Records = unreadableStore{Store: stack.Records}
			},
			expectedError: "red store",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			stack := Stack{Manifest: decodeManifest(t, manifestWithoutAPI), Records: memory.New(nil)}
			tc.breakStack(world, &stack)

			_, err := world.engine.Up(t.Context(), stack, UpOptions{})
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %q", tc.expectedError, err)
			}
			if strings.Contains(err.Error(), escape) {
				t.Errorf("expected no escape sequence, got %q", err)
			}
		})
	}
}

// failInstallers makes the installer of database fail with a message.
func (w *fakeWorld) failInstallers(message string) {
	w.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1, Message: message}
	})
}

// Every method of the engine that returns an error is called, in a world where everything
// fails: a method that is added is checked too.
func TestEveryMethodSanitizesItsError(t *testing.T) {
	// Given a registry, a target, records and a home that all fail
	world := newFakeWorld(t)
	world.engine.bundleSource = failingBundleSource{}
	world.engine.plugins.Orchestrators = orchestrator.Factories{
		"swarm": func(plugin.Config) (orchestrator.Orchestrator, error) {
			return nil, errors.New(textWithEscape + " daemon")
		},
	}
	world.engine.plugins.Records = records.StoreFactories{
		file.Scheme: func(records.Location) (records.Store, error) {
			return nil, errors.New(textWithEscape + " place")
		},
	}
	homeName := textWithEscape
	if runtime.GOOS == "windows" {
		// Windows refuses this name.
		homeName = "home"
	}
	world.engine.home = filepath.Join(t.TempDir(), homeName)
	if err := os.WriteFile(world.engine.home, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// arguments are given to the parameters of their type. The other parameters are zero.
	arguments := []any{
		t.Context(),
		Stack{Manifest: decodeManifest(t, manifestWithoutAPI), Records: failingStore{}},
		"shop",
		BuildOptions{Files: []string{textWithEscape}},
		&plan.Plan{
			SchemaVersion: plan.SchemaVersion,
			Stack:         "shop",
			Request: plan.Request{
				Direction: plan.DirectionUp,
				Policy:    plan.PolicyConverge,
			},
		},
	}
	engineValue := reflect.ValueOf(world.engine)
	calledMethodCount := 0
	for i := range engineValue.NumMethod() {
		methodName := engineValue.Type().Method(i).Name
		method := engineValue.Method(i)
		lastResultType := method.Type().Out(method.Type().NumOut() - 1)
		if lastResultType != reflect.TypeFor[error]() {
			continue
		}
		calledMethodCount++

		t.Run(methodName, func(t *testing.T) {
			if runtime.GOOS == "windows" && methodName == "ListStacks" {
				t.Skip("for Windows, a home that is a file is a home that does not exist")
			}
			var methodArguments []reflect.Value
			for j := range method.Type().NumIn() {
				methodArgument := reflect.Zero(method.Type().In(j))
				for _, argument := range arguments {
					if reflect.TypeOf(argument).AssignableTo(methodArgument.Type()) {
						methodArgument = reflect.ValueOf(argument)
					}
				}
				methodArguments = append(methodArguments, methodArgument)
			}

			results := method.Call(methodArguments)

			err, _ := results[len(results)-1].Interface().(error)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), "red") {
				t.Errorf("expected the error of what failed, got %q", err)
			}
			if strings.Contains(err.Error(), escape) {
				t.Errorf("expected no escape sequence, got %q", err)
			}
		})
	}
	if calledMethodCount == 0 {
		t.Error("expected methods that return an error")
	}
}

// What errors.As finds in an error is sanitized as its text is.
func TestSanitizeErrorAs(t *testing.T) {
	t.Run("diagnostics", func(t *testing.T) {
		err := fmt.Errorf("%s: %w", textWithEscape, errdefs.Diagnostics{
			{
				Subject: textWithEscape,
				Summary: textWithEscape,
				Detail:  textWithEscape,
				Kind:    errdefs.ErrPrecondition,
			},
		})
		sanitizeError(&err)

		diagnostics := errdefs.AsDiagnostics(err)
		if len(diagnostics) != 1 {
			t.Errorf("expected one diagnostic, got %d", len(diagnostics))
		}
		checkNoEscapeSequence(t, "diagnostics", diagnostics)
		if !errors.Is(err, errdefs.ErrPrecondition) {
			t.Errorf("expected ErrPrecondition, got %v", err)
		}
		if strings.Contains(err.Error(), escape) {
			t.Errorf("expected no escape sequence, got %q", err)
		}
	})

	t.Run("lock error", func(t *testing.T) {
		var err error = &records.LockError{
			Stack: textWithEscape,
			Info:  records.LockInfo{ID: textWithEscape, Who: textWithEscape},
		}
		sanitizeError(&err)

		if !errors.Is(err, errdefs.ErrLocked) {
			t.Errorf("expected ErrLocked, got %v", err)
		}
		var lockError *records.LockError
		if !errors.As(err, &lockError) {
			t.Fatalf("expected a LockError, got %v", err)
		}
		checkNoEscapeSequence(t, "lock error", lockError)
	})
}
