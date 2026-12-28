package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/cnabio/cnab-go/secrets"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/source"
)

var testTargetID = records.TargetID{Kind: "swarm", ID: "k2x9"}

// recordKilledRun records a run as pending, as a nemo that is killed before its installer
// starts leaves it.
func recordKilledRun(t *testing.T, world *fakeWorld, openedStore records.Store, installationName, version, runID, action string) {
	t.Helper()
	killedStore := store.NewStackRecordsStore(openedStore, "shop", "nemo killed", nil)
	stackRecords, err := killedStore.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var recordedInputs records.Inputs
	if stackRecords != nil && stackRecords.Installations[installationName] != nil {
		recordedInputs = stackRecords.Installations[installationName].Inputs
	}
	runBundle := world.bundles.bundles["docker://registry.example.com/shop/"+installationName+":"+version]
	pendingRun := records.PendingRun{
		ID:     runID,
		Action: action,
		Target: testTargetID,
		Inputs: recordedInputs,
		Bundle: runBundle.ToRecord(),
	}
	err = store.NewRecorder(killedStore, stackRecords, 10, time.Now).RecordRunStart(t.Context(), installationName, pendingRun, runBundle.JSON)
	if err != nil {
		t.Fatal(err)
	}
}

// addRunObject adds the run object of a run that a killed nemo started. exit is how its
// installer ended or, if it still runs, how it will end when it is stopped.
func addRunObject(world *fakeWorld, installationName, runID, action string, state driver.State, exit driver.Exit) {
	var endedAt time.Time
	if state == driver.StateExited {
		endedAt = time.Now()
	}
	world.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: installationName,
			RunID:        runID,
			Target:       testTargetID,
		},
		Action:   action,
		Modifies: true,
		State:    state,
		EndedAt:  endedAt,
	}, exit)
}

// listRunObjectActions lists the run objects of shop that are on the target, by what they
// did: "install api".
func (w *fakeWorld) listRunObjectActions(t *testing.T) []string {
	t.Helper()
	runObjects, err := w.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, runObject := range runObjects {
		actions = append(actions, runObject.Action+" "+runObject.Installation)
	}
	slices.Sort(actions)
	return actions
}

// findRun returns a run as it is recorded.
func findRun(t *testing.T, world *fakeWorld, openedStore records.Store, installationName, runID string) records.Run {
	t.Helper()
	stackRecords, _, err := world.engine.GetRecords(t.Context(), Stack{Name: "shop", Records: openedStore})
	if err != nil {
		t.Fatal(err)
	}
	runs := stackRecords.Installations[installationName].Runs
	for _, run := range runs {
		if run.ID == runID {
			return run
		}
	}
	t.Fatalf("expected the run %s of %s in the records, got %+v", runID, installationName, runs)
	return records.Run{}
}

// changeStackRecords changes the records without the engine, as anyone who can write them does.
func changeStackRecords(t *testing.T, world *fakeWorld, stack Stack, change func(stackRecords *records.StackRecords)) {
	t.Helper()
	openedStore, _, err := world.engine.openRecords(stack)
	if err != nil {
		t.Fatal(err)
	}
	recordsStore := store.NewStackRecordsStore(openedStore, "shop", "nemo 0.22.0", nil)
	stackRecords, err := recordsStore.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	err = store.NewRecorder(recordsStore, stackRecords, 10, time.Now).Update(t.Context(), change)
	if err != nil {
		t.Fatal(err)
	}
}

// installAndPlan installs shop, and returns it with the plan of its next up.
func installAndPlan(t *testing.T, world *fakeWorld, openedStore records.Store) (Stack, *plan.Plan) {
	t.Helper()
	shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: openedStore}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return shop, reviewedPlan
}

// listDiagnosticTexts returns the warnings of a plan, then its notes.
func listDiagnosticTexts(diagnosedPlan *plan.Plan) []string {
	var texts []string
	for _, warning := range diagnosedPlan.Warnings {
		texts = append(texts, warning.Error())
	}
	for _, note := range diagnosedPlan.Notes {
		texts = append(texts, note.Error())
	}
	return texts
}

// newConstantSources returns sources that have this value for every environment variable,
// and nothing else.
func newConstantSources(value string) secrets.Store {
	return source.Func(func(kind, _ string) (string, error) {
		if kind != "env" {
			return "", errdefs.Errorf(errdefs.ErrInvalid, "source %s: this version of nemo only supports env", kind)
		}
		return value, nil
	})
}
