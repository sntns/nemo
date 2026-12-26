package engine

// Random commands on one stack, whose installers fail and whose nemo is killed at any
// call. Whatever happened, no installer is started from a wrong state, and the stack ends
// as its last manifest says.

import (
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// NEMO_STORIES is the number of stories to run, 200 by default. A story is always the
// same for its seed.
func TestRandomCommands(t *testing.T) {
	storyCount := 200
	requestedStoryCount, err := strconv.Atoi(os.Getenv("NEMO_STORIES"))
	if err == nil {
		storyCount = requestedStoryCount
	}

	tests := map[string]struct {
		areRecordsSavedByCaller bool
	}{
		"records written during the command":     {areRecordsSavedByCaller: false},
		"records saved by the caller at its end": {areRecordsSavedByCaller: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			for seed := range storyCount {
				story := &randomStory{
					random:                  rand.New(rand.NewSource(int64(seed))),
					world:                   newStrictWorld(t),
					homeBackend:             memory.New(nil),
					areRecordsSavedByCaller: test.areRecordsSavedByCaller,
				}
				if err := story.run(t); err != nil {
					t.Errorf("story %d: %v\n%s", seed, err, strings.Join(story.log, "\n"))
				}
			}
		})
	}
}

// randomStory is a sequence of random commands on one stack.
type randomStory struct {
	random *rand.Rand
	world  *strictWorld

	// homeBackend has the records that a command writes as it goes.
	homeBackend *memory.Backend
	// areRecordsSavedByCaller is true for a caller that keeps the records itself, as
	// Terraform: it saves savedDocument once a command ended. A command that is killed
	// saves nothing.
	areRecordsSavedByCaller bool
	savedDocument           []byte

	// log has a line for each command, to read when the story goes wrong.
	log []string
}

// randomCommand is an up or a down of a story, and what happens to it.
type randomCommand struct {
	manifest string
	// expectedInstallations are what is deployed if the command succeeds, by name: a
	// version and a size.
	expectedInstallations map[string]string

	isDown bool
	// installationNames are those that the command names; empty for the whole stack.
	installationNames []string
	policy            plan.Policy

	// failingInstallation is the one whose installers fail; empty for none.
	failingInstallation string
	callsBeforeKill     int
	completesLastCall   bool
}

func (c randomCommand) String() string {
	names := strings.Join(c.installationNames, " ")
	if c.isDown {
		return fmt.Sprintf("down [%s]", names)
	}
	return fmt.Sprintf("up [%s] %s of %v", names, c.policy, c.expectedInstallations)
}

// run runs random commands, then checks that the stack can still be repaired and removed.
// It returns what went wrong.
func (s *randomStory) run(t *testing.T) error {
	commandCount := 2 + s.random.Intn(5)
	for range commandCount {
		command := s.pickCommand()
		s.world.failingInstallation = command.failingInstallation
		ranCount := len(s.world.installerActions)

		result, isKilled, err := s.runCommand(t, command)
		s.waitForInstallers(t)
		s.log = append(s.log, fmt.Sprintf(
			"%v, failing installation %q, killed %t: ran %q, returned %v",
			command, command.failingInstallation, isKilled, s.world.installerActions[ranCount:], err,
		))
		if command.isDown && s.hasUnsavedUninstall(t) {
			s.savedDocument = nil // a person makes the caller forget the stack
		}

		// Whatever happened, no installer was started from a wrong state
		if len(s.world.wrongActions) > 0 {
			return fmt.Errorf("an installer was started from a wrong state: %s", strings.Join(s.world.wrongActions, "; "))
		}

		// A whole command that nobody killed did what it was asked, or an installer failed
		if isKilled || len(command.installationNames) > 0 {
			continue
		}
		if err == nil && !maps.Equal(s.listKnownInstallations(result), command.expectedInstallations) {
			return fmt.Errorf("the command succeeded, expected %v deployed, got %v", command.expectedInstallations, s.world.deployed)
		}
		if err != nil && command.failingInstallation == "" {
			return fmt.Errorf("the command failed though no installer fails: %w", err)
		}
	}
	return s.finish(t)
}

// finish runs an up, then a down, that nothing disturbs: both must succeed, and leave
// nothing.
func (s *randomStory) finish(t *testing.T) error {
	s.world.failingInstallation = ""
	manifestText, expectedInstallations := s.pickManifest()
	lastUp := randomCommand{
		manifest:              manifestText,
		expectedInstallations: expectedInstallations,
		policy:                plan.PolicyOnChange,
		callsBeforeKill:       neverKilled,
	}
	lastDown := randomCommand{
		manifest:              manifestText,
		expectedInstallations: map[string]string{},
		isDown:                true,
		callsBeforeKill:       neverKilled,
	}

	var result *Result
	for _, command := range []randomCommand{lastUp, lastDown} {
		var err error
		result, _, err = s.runCommand(t, command)
		s.log = append(s.log, fmt.Sprintf("at the end, %v: ran in all %q, returned %v", command, s.world.installerActions, err))
		if err != nil {
			return fmt.Errorf("the last %v failed: %w", command, err)
		}
		if len(s.world.wrongActions) > 0 {
			return fmt.Errorf("an installer was started from a wrong state: %s", strings.Join(s.world.wrongActions, "; "))
		}
		if !maps.Equal(s.listKnownInstallations(result), command.expectedInstallations) {
			return fmt.Errorf("after the last %v, expected %v deployed, got %v", command, command.expectedInstallations, s.world.deployed)
		}
	}

	// No run object stays, but those that the down warned of
	runObjects, err := s.world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		return err
	}
	for _, runObject := range runObjects {
		isWarned := slices.ContainsFunc(result.Plan.Warnings, func(warning errdefs.Diagnostic) bool {
			return strings.Contains(warning.Summary, runObject.RunID)
		})
		if !isWarned {
			return fmt.Errorf("the last down left the run object %+v", runObject)
		}
	}
	if len(s.world.deployed) == 0 && s.world.target.HasNetwork("shop_default") {
		return errors.New("the last down left the network of the stack")
	}
	return nil
}

// runCommand runs a command in a process of its own.
func (s *randomStory) runCommand(t *testing.T, command randomCommand) (result *Result, isKilled bool, err error) {
	t.Helper()
	process := &killableProcess{
		callsBeforeKill:   command.callsBeforeKill,
		completesLastCall: command.completesLastCall,
	}
	backend := s.homeBackend
	if s.areRecordsSavedByCaller {
		backend = memory.New(s.savedDocument)
	}
	processBackend := killableBackend{Backend: backend, process: process}

	s.world.engine.plugins.Drivers = driver.Factories{
		"docker": killableDriver{FakeDriver: s.world.driver, process: process}.Open,
	}
	s.world.wrapOrchestrator(func(fakeOrchestrator *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return killableOrchestrator{FakeOrchestrator: fakeOrchestrator, process: process}
	})
	s.world.engine.plugins.Records = records.BackendFactories{
		file.Scheme: func(records.Location) (records.Backend, error) {
			return processBackend, nil
		},
	}
	stack := Stack{Manifest: decodeManifest(t, command.manifest)}
	if s.areRecordsSavedByCaller {
		stack.RecordsBackend = processBackend
	}

	if command.isDown {
		result, err = s.world.engine.Down(t.Context(), stack, DownOptions{
			Installations: command.installationNames,
		})
	} else {
		result, err = s.world.engine.Up(t.Context(), stack, UpOptions{
			Installations: command.installationNames,
			Policy:        command.policy,
		})
	}

	isKilled = process.hasBeenKilled()
	if s.areRecordsSavedByCaller && !isKilled {
		s.savedDocument = backend.Document()
	}
	return result, isKilled, err
}

// waitForInstallers waits for the installers that a killed nemo left.
func (s *randomStory) waitForInstallers(t *testing.T) {
	t.Helper()
	runObjects, err := s.world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	for _, runObject := range runObjects {
		if _, err := s.world.driver.Wait(t.Context(), runObject.RunReference, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// hasUnsavedUninstall returns true if the records that the caller saved have an
// installation that is not deployed, and no run object tells how it went: a down was
// killed at its last call, before its caller saved the records. nemo does not repair
// this: a person has to make the caller forget the stack, as with terraform state rm.
func (s *randomStory) hasUnsavedUninstall(t *testing.T) bool {
	t.Helper()
	if s.savedDocument == nil {
		return false
	}
	stackRecords, err := records.Decode("shop", s.savedDocument)
	if err != nil {
		t.Fatal(err)
	}
	runObjects, err := s.world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	for installationName := range stackRecords.ListPresentVersions() {
		_, isDeployed := s.world.deployed[installationName]
		hasRunObject := slices.ContainsFunc(runObjects, func(runObject driver.RunObject) bool {
			return runObject.Installation == installationName
		})
		if !isDeployed && !hasRunObject {
			return true
		}
	}
	return false
}

// listKnownInstallations returns what is deployed, without what the command warned that
// it does not know.
func (s *randomStory) listKnownInstallations(result *Result) map[string]string {
	knownInstallations := maps.Clone(s.world.deployed)
	if result == nil {
		return knownInstallations
	}
	for _, warning := range result.Plan.Warnings {
		if strings.Contains(warning.Summary, "neither the manifest nor the records contain") {
			delete(knownInstallations, warning.Subject)
		}
	}
	return knownInstallations
}

// pickCommand draws a command. The order of the draws makes the story of a seed: another
// order gives other stories.
func (s *randomStory) pickCommand() randomCommand {
	command := randomCommand{callsBeforeKill: neverKilled}
	command.manifest, command.expectedInstallations = s.pickManifest()

	// An installer fails in one command of four
	if s.random.Intn(4) == 0 {
		command.failingInstallation = s.pickString("a", "b", "c", "d")
	}
	// One nemo of two is to be killed, but many commands end before that call: half of
	// them make fewer than 20.
	if s.random.Intn(2) == 0 {
		command.callsBeforeKill = s.random.Intn(30)
		command.completesLastCall = s.random.Intn(2) == 0
	}
	command.policy = plan.Policy(s.pickString(string(plan.PolicyConverge), string(plan.PolicyOnChange)))

	// Seven commands of ten are an up of the whole stack
	switch s.random.Intn(10) {
	case 0:
		command.isDown = true
		command.expectedInstallations = map[string]string{}
	case 1:
		command.isDown = true
		command.installationNames = []string{s.pickString("a", "b", "c", "d")}
	case 2:
		command.installationNames = []string{s.pickString("a", "b", "c", "d")}
	}
	return command
}

// pickManifest draws a manifest, and returns what it installs.
func (s *randomStory) pickManifest() (manifestText string, expectedInstallations map[string]string) {
	manifestText = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
`
	expectedInstallations = map[string]string{}
	installationNames := s.pickString("a", "a b", "a b c", "a d", "d c b a")
	for _, installationName := range strings.Fields(installationNames) {
		version := s.pickString("1.0.0", "2.0.0")
		size := s.pickString("small", "large")
		manifestText += fmt.Sprintf("  - {name: %s, bundle: {version: %s}, parameters: {size: %s}}\n", installationName, version, size)
		expectedInstallations[installationName] = version + " " + size
	}
	return manifestText, expectedInstallations
}

func (s *randomStory) pickString(choices ...string) string {
	return choices[s.random.Intn(len(choices))]
}
