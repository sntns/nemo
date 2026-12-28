package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func newPendingRun(runID, action string) records.PendingRun {
	return records.PendingRun{
		ID:     runID,
		Action: action,
		Bundle: records.BundleRef{
			Digest:  "sha256:" + runID,
			Version: "1." + runID,
		},
	}
}

// loadInstallation returns an installation as the next command would load it.
func loadInstallation(t *testing.T, recordsStore records.Store, installationName string) *records.Installation {
	t.Helper()
	stackRecords, err := newStore(recordsStore).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stackRecords == nil || stackRecords.Installations[installationName] == nil {
		t.Fatalf("expected %s in the records, got %+v", installationName, stackRecords)
	}
	return stackRecords.Installations[installationName]
}

func TestUpdateSaveError(t *testing.T) {
	recordsStore := unwritableStore{memory.New(nil)}
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("01", records.ActionInstall), []byte(`{}`))
	if !errors.Is(err, errConnectionReset) {
		t.Fatalf("expected the error of the store, got %v", err)
	}
	if stackRecords := recorder.StackRecords(); len(stackRecords.Installations) > 0 || stackRecords.Serial != 0 {
		t.Errorf("expected the change dropped, got %+v", stackRecords)
	}
}

// The installations of a command run in parallel and share one Recorder.
func TestRecorderConcurrentRuns(t *testing.T) {
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			installationName := fmt.Sprint("app", i)
			pendingRun := newPendingRun(installationName, records.ActionInstall)
			if err := recorder.RecordRunStart(t.Context(), installationName, pendingRun, []byte(`{}`)); err != nil {
				t.Error(err)
			}
			if err := recorder.RecordInstallerStarted(t.Context(), installationName); err != nil {
				t.Error(err)
			}
			if _, err := recorder.RecordRunEnd(t.Context(), installationName, store.RunResult{Status: records.Succeeded}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	stackRecords, err := newStore(recordsStore).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if installedCount := len(stackRecords.ListPresentVersions()); installedCount != 20 {
		t.Errorf("expected 20 installations, got %d", installedCount)
	}
	if len(stackRecords.Bundles) != 20 {
		t.Errorf("expected 20 bundles, got %d", len(stackRecords.Bundles))
	}
	if stackRecords.Serial != 60 {
		t.Errorf("expected 60 writes, got %d", stackRecords.Serial)
	}
}

// A dry run has no store: it changes neither a document nor the records it was
// given.
func TestRecorderWithoutStore(t *testing.T) {
	loadedRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{
			"api": {PendingRun: &records.PendingRun{ID: "01", Action: records.ActionInstall}},
		},
	}
	recorder := store.NewRecorder(nil, loadedRecords, 10, time.Now)
	if _, err := recorder.RecordRecoveredRun(t.Context(), "api", newPendingRun("01", records.ActionInstall), nil, store.RunResult{Status: records.Succeeded}); err != nil {
		t.Fatal(err)
	}
	if !recorder.StackRecords().Installations["api"].Installed {
		t.Error("expected api installed for the recorder")
	}
	if loadedRecords.Installations["api"].PendingRun == nil {
		t.Error("expected the loaded records unchanged")
	}
}

func TestRecordReturnsCopy(t *testing.T) {
	stackRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{
			"api": {Installed: true},
		},
	}
	recorder := store.NewRecorder(nil, stackRecords, 10, time.Now)
	recorder.StackRecords().Installations["api"].Installed = false
	delete(recorder.StackRecords().Installations, "api")

	api := recorder.StackRecords().Installations["api"]
	if api == nil || !api.Installed {
		t.Errorf("expected api still installed, got %+v", api)
	}
}

func TestRecordedBundleIsUnchanged(t *testing.T) {
	const bundle = `{ "name" : "api", "size": 12345678901234567890, "text": "a<b" }`
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("01", records.ActionInstall), []byte(bundle)); err != nil {
		t.Fatal(err)
	}
	stackRecords, err := newStore(recordsStore).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var recordedBundle struct {
		Size json.RawMessage `json:"size"`
		Text string          `json:"text"`
	}
	if err := json.Unmarshal(stackRecords.Bundles["sha256:01"], &recordedBundle); err != nil {
		t.Fatal(err)
	}
	if string(recordedBundle.Size) != "12345678901234567890" || recordedBundle.Text != "a<b" {
		t.Errorf("expected the values of %s, got %s", bundle, stackRecords.Bundles["sha256:01"])
	}
}
