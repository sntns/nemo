package store_test

import (
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestNewDryRunRecorder(t *testing.T) {
	loadedRecords := &records.StackRecords{Serial: 4}
	recorder := store.NewDryRunRecorder(loadedRecords, 10, time.Now)

	err := recorder.Update(t.Context(), func(stackRecords *records.StackRecords) {
		stackRecords.Installations["api"] = &records.Installation{Installed: true}
	})
	if err != nil {
		t.Fatal(err)
	}

	stackRecords := recorder.StackRecords()
	if stackRecords.Installations["api"] == nil {
		t.Error("expected the change in the records of the recorder")
	}
	if stackRecords.Serial != 4 {
		t.Errorf("expected the serial 4 of the records that were loaded, got %d", stackRecords.Serial)
	}
	if len(loadedRecords.Installations) > 0 {
		t.Errorf("expected the records that were loaded unchanged, got %+v", loadedRecords.Installations)
	}
}

func TestNewDryRunRecorderWithoutRecords(t *testing.T) {
	recorder := store.NewDryRunRecorder(nil, 10, time.Now)

	if recorder.StackRecords() == nil {
		t.Error("expected empty records, got nil")
	}
}
