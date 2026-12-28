package store_test

import (
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestRecordRecoveredRunPending(t *testing.T) {
	// Given a pending run, left by a nemo that was killed
	recordsStore := memory.New(nil)
	killedRecorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	if err := killedRecorder.RecordRunStart(t.Context(), "api", newPendingRun("01", records.ActionInstall), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}

	// When the next one finds that it succeeded
	recorder := store.NewRecorder(newStore(recordsStore), killedRecorder.StackRecords(), 10, time.Now)
	endedAt := time.Date(2026, 5, 4, 9, 30, 0, 0, time.UTC)
	run, err := recorder.RecordRecoveredRun(t.Context(), "api", newPendingRun("01", records.ActionInstall), nil, store.RunResult{
		Status:  records.Succeeded,
		EndedAt: endedAt,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Then it is recorded as it ended
	if run.Status != records.Succeeded || !run.Ended.Equal(endedAt) {
		t.Errorf("expected a run that succeeded at %s, got %+v", endedAt, run)
	}
}

// The records do not have the inputs of this run: it is recorded as failed, so that
// the next up runs it again.
func TestRecordRecoveredRunUnknown(t *testing.T) {
	for _, installationName := range []string{"api", "web"} {
		t.Run(installationName, func(t *testing.T) {
			// Given records that have api, but neither web nor the run
			recordsStore := memory.New(nil)
			recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
			if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("01", records.ActionInstall), []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := recorder.RecordRunEnd(t.Context(), "api", store.RunResult{Status: records.Succeeded}); err != nil {
				t.Fatal(err)
			}

			run, err := recorder.RecordRecoveredRun(t.Context(), installationName, newPendingRun("02", records.ActionInstall), []byte(`{}`), store.RunResult{Status: records.Succeeded})
			if err != nil {
				t.Fatal(err)
			}

			if run.Status != records.Failed {
				t.Errorf("expected a failed run, got %+v", run)
			}
			installation := loadInstallation(t, recordsStore, installationName)
			if installation.LastAppliedRun.ID != "02" || installation.LastRun().ID != "02" {
				t.Errorf("expected 02 as the last run, got %+v", installation)
			}
		})
	}
}

// Only an installation that was installed can be upgraded, even if the upgrade
// failed.
func TestRecordRecoveredRunUnknownUpgrade(t *testing.T) {
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	if _, err := recorder.RecordRecoveredRun(t.Context(), "api", newPendingRun("02", records.ActionUpgrade), nil, store.RunResult{Status: records.Failed}); err != nil {
		t.Fatal(err)
	}
	if api := loadInstallation(t, recordsStore, "api"); !api.Installed {
		t.Errorf("expected api installed, got %+v", api)
	}
}

func TestRecordRecoveredRunReplacesPendingRun(t *testing.T) {
	// Given an installation that has a pending upgrade
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
	if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("01", records.ActionInstall), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := recorder.RecordRunEnd(t.Context(), "api", store.RunResult{Status: records.Succeeded}); err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("03", records.ActionUpgrade), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}

	// When an uninstall that the records do not have is recovered
	if _, err := recorder.RecordRecoveredRun(t.Context(), "api", newPendingRun("04", records.ActionUninstall), nil, store.RunResult{Status: records.Succeeded}); err != nil {
		t.Fatal(err)
	}

	// Then the upgrade is recorded as failed, and api as uninstalled
	api := loadInstallation(t, recordsStore, "api")
	if len(api.Runs) != 3 {
		t.Fatalf("expected three runs, got %+v", api.Runs)
	}
	if replacedRun := api.Runs[1]; replacedRun.ID != "03" || replacedRun.Status != records.Failed {
		t.Errorf("expected 03 failed, got %+v", replacedRun)
	}
	if api.IsPresent() || api.PendingRun != nil {
		t.Errorf("expected api uninstalled and no pending run, got %+v", api)
	}
}
