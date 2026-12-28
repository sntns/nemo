package store_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestCopyRecords(t *testing.T) {
	const shopDocument = `{"schemaVersion":1,"name":"shop","installations":{"api":{"installed":true}}}`
	const differentDocument = `{"schemaVersion":1,"name":"shop","installations":{"api":{"installed":false}}}`

	tests := []struct {
		name                     string
		sourceDocument           string
		destinationDocument      string
		expectedHasRecordsToCopy bool
		expectedError            error
		expectedDocument         string
	}{
		{
			name:                "no records to copy",
			destinationDocument: differentDocument,
			expectedDocument:    differentDocument,
		},
		{
			name:                     "empty destination",
			sourceDocument:           shopDocument,
			expectedHasRecordsToCopy: true,
			expectedDocument:         shopDocument,
		},
		{
			name:                "already copied",
			sourceDocument:      shopDocument,
			destinationDocument: shopDocument,
			expectedDocument:    shopDocument,
		},
		{
			name:                "different records in the destination",
			sourceDocument:      shopDocument,
			destinationDocument: differentDocument,
			expectedError:       errdefs.ErrAlreadyExists,
			expectedDocument:    differentDocument,
		},
		{
			name:                "damaged records in the destination",
			sourceDocument:      shopDocument,
			destinationDocument: "x",
			expectedError:       errdefs.ErrIntegrity,
			expectedDocument:    "x",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := memory.New(nil)
			if tc.sourceDocument != "" {
				source = memory.New([]byte(tc.sourceDocument))
			}
			destination := memory.New(nil)
			if tc.destinationDocument != "" {
				destination = memory.New([]byte(tc.destinationDocument))
			}

			hasRecordsToCopy, err := store.HasRecordsToCopy(t.Context(), newStore(source), newStore(destination), records.TargetID{})
			if !errors.Is(err, tc.expectedError) {
				t.Errorf("HasRecordsToCopy: expected the error %v, got %v", tc.expectedError, err)
			}
			if hasRecordsToCopy != tc.expectedHasRecordsToCopy {
				t.Errorf("HasRecordsToCopy: expected %v, got %v", tc.expectedHasRecordsToCopy, hasRecordsToCopy)
			}
			if string(destination.Document()) != tc.destinationDocument {
				t.Errorf("HasRecordsToCopy: expected the destination unchanged, got %s", destination.Document())
			}

			err = store.CopyRecords(t.Context(), newStore(source), newStore(destination), records.TargetID{})
			if !errors.Is(err, tc.expectedError) {
				t.Errorf("CopyRecords: expected the error %v, got %v", tc.expectedError, err)
			}
			if string(destination.Document()) != tc.expectedDocument {
				t.Errorf("CopyRecords: expected %s in the destination, got %s", tc.expectedDocument, destination.Document())
			}
			if string(source.Document()) != tc.sourceDocument {
				t.Errorf("CopyRecords: expected the source unchanged, got %s", source.Document())
			}
		})
	}

	t.Run("unreadable destination", func(t *testing.T) {
		source := memory.New([]byte(shopDocument))
		destination := unreadableStore{memory.New(nil)}
		err := store.CopyRecords(t.Context(), newStore(source), newStore(destination), records.TargetID{})
		if !errors.Is(err, errConnectionReset) {
			t.Errorf("expected the error of the store, got %v", err)
		}
	})
}

// installedVersions are the versions of the installations, by target. The zero
// target has the installations that are on no target.
type installedVersions map[records.TargetID]map[string]string

// newDocument returns the document of shop with these installations.
func newDocument(t *testing.T, selectedTargetID records.TargetID, versions installedVersions) []byte {
	t.Helper()
	stackRecords := &records.StackRecords{
		SchemaVersion: 1,
		Name:          "shop",
		Serial:        7,
		Installations: map[string]*records.Installation{},
		OtherTargets:  map[string]*records.TargetRecords{},
	}
	for targetID, targetVersions := range versions {
		installations := map[string]*records.Installation{}
		for installationName, version := range targetVersions {
			installations[installationName] = &records.Installation{
				Installed: true,
				LastAppliedRun: records.Run{
					ID:      "01" + version,
					Action:  records.ActionInstall,
					Target:  targetID,
					Version: version,
				},
			}
		}
		if targetID.IsZero() || targetID == selectedTargetID {
			for installationName, installation := range installations {
				stackRecords.Installations[installationName] = installation
			}
			continue
		}
		stackRecords.OtherTargets[targetID.String()] = &records.TargetRecords{Installations: installations}
	}
	document, err := json.Marshal(stackRecords)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// describeTarget returns the installations of a target, with those that are on no
// target: "api 1, bucket 3". It returns "none" if there are no records at all.
func describeTarget(t *testing.T, recordsStore *memory.Store, targetID records.TargetID) string {
	t.Helper()
	stackRecords, err := newStore(recordsStore).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stackRecords == nil {
		return "none"
	}
	stackRecords.SelectTarget(targetID)
	installations := []string{}
	for installationName, installation := range stackRecords.Installations {
		installations = append(installations, installationName+" "+installation.LastAppliedRun.Version)
	}
	slices.Sort(installations)
	return strings.Join(installations, ", ")
}

func TestCopyRecordsOfOneTarget(t *testing.T) {
	noTarget := records.TargetID{}
	dev := records.TargetID{Kind: "swarm", ID: "dev"}
	prod := records.TargetID{Kind: "swarm", ID: "prod"}

	tests := []struct {
		name                     string
		sourceVersions           installedVersions
		destinationVersions      installedVersions
		expectedHasRecordsToCopy bool
		expectedError            error
		expectedDestinationDev   string
		expectedDestinationProd  string
		expectedSourceDev        string
		expectedSourceProd       string
	}{
		{
			name: "one target of two",
			sourceVersions: installedVersions{
				dev:      {"api": "1"},
				prod:     {"api": "2"},
				noTarget: {"bucket": "3"},
			},
			expectedHasRecordsToCopy: true,
			expectedDestinationDev:   "api 1, bucket 3",
			expectedDestinationProd:  "bucket 3",
			expectedSourceDev:        "",
			expectedSourceProd:       "api 2",
		},
		{
			name:                     "only target",
			sourceVersions:           installedVersions{dev: {"api": "1"}},
			expectedHasRecordsToCopy: true,
			expectedDestinationDev:   "api 1",
			expectedDestinationProd:  "",
			expectedSourceDev:        "none",
			expectedSourceProd:       "none",
		},
		{
			name:                     "other target in the destination",
			sourceVersions:           installedVersions{dev: {"api": "1"}},
			destinationVersions:      installedVersions{prod: {"api": "2"}},
			expectedHasRecordsToCopy: true,
			expectedDestinationDev:   "api 1",
			expectedDestinationProd:  "api 2",
			expectedSourceDev:        "none",
			expectedSourceProd:       "none",
		},
		{
			name:                    "different records of the target in the destination",
			sourceVersions:          installedVersions{dev: {"api": "1"}},
			destinationVersions:     installedVersions{dev: {"api": "9"}},
			expectedError:           errdefs.ErrAlreadyExists,
			expectedDestinationDev:  "api 9",
			expectedDestinationProd: "",
			expectedSourceDev:       "api 1",
			expectedSourceProd:      "",
		},
		{
			name:                    "only another target in the source",
			sourceVersions:          installedVersions{prod: {"api": "2"}},
			expectedDestinationDev:  "none",
			expectedDestinationProd: "none",
			expectedSourceDev:       "",
			expectedSourceProd:      "api 2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := memory.New(newDocument(t, prod, tc.sourceVersions))
			destination := memory.New(nil)
			if tc.destinationVersions != nil {
				destination = memory.New(newDocument(t, prod, tc.destinationVersions))
			}
			destinationDocument := string(destination.Document())

			hasRecordsToCopy, err := store.HasRecordsToCopy(t.Context(), newStore(source), newStore(destination), dev)
			if !errors.Is(err, tc.expectedError) {
				t.Errorf("HasRecordsToCopy: expected the error %v, got %v", tc.expectedError, err)
			}
			if hasRecordsToCopy != tc.expectedHasRecordsToCopy {
				t.Errorf("HasRecordsToCopy: expected %v, got %v", tc.expectedHasRecordsToCopy, hasRecordsToCopy)
			}
			if string(destination.Document()) != destinationDocument {
				t.Errorf("HasRecordsToCopy: expected the destination unchanged, got %s", destination.Document())
			}

			err = store.CopyRecords(t.Context(), newStore(source), newStore(destination), dev)
			if !errors.Is(err, tc.expectedError) {
				t.Fatalf("CopyRecords: expected the error %v, got %v", tc.expectedError, err)
			}
			if tc.expectedHasRecordsToCopy {
				if err := store.RemoveCopiedRecords(t.Context(), newStore(source), dev); err != nil {
					t.Fatal(err)
				}
			}

			if got := describeTarget(t, destination, dev); got != tc.expectedDestinationDev {
				t.Errorf("dev in the destination: expected %q, got %q", tc.expectedDestinationDev, got)
			}
			if got := describeTarget(t, destination, prod); got != tc.expectedDestinationProd {
				t.Errorf("prod in the destination: expected %q, got %q", tc.expectedDestinationProd, got)
			}
			if got := describeTarget(t, source, dev); got != tc.expectedSourceDev {
				t.Errorf("dev in the source: expected %q, got %q", tc.expectedSourceDev, got)
			}
			if got := describeTarget(t, source, prod); got != tc.expectedSourceProd {
				t.Errorf("prod in the source: expected %q, got %q", tc.expectedSourceProd, got)
			}
		})
	}
}

func TestCopyRecordsOfAllTargets(t *testing.T) {
	dev := records.TargetID{Kind: "swarm", ID: "dev"}
	prod := records.TargetID{Kind: "swarm", ID: "prod"}
	staging := records.TargetID{Kind: "swarm", ID: "staging"}
	source := memory.New(newDocument(t, prod, installedVersions{
		dev:                {"api": "1"},
		prod:               {"api": "2"},
		records.TargetID{}: {"bucket": "3"},
	}))
	destination := memory.New(newDocument(t, staging, installedVersions{
		staging: {"api": "4"},
	}))

	hasRecordsToCopy, err := store.HasRecordsToCopy(t.Context(), newStore(source), newStore(destination), records.TargetID{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasRecordsToCopy {
		t.Error("expected records to copy")
	}
	if err := store.CopyRecords(t.Context(), newStore(source), newStore(destination), records.TargetID{}); err != nil {
		t.Fatal(err)
	}

	if got, expected := describeTarget(t, destination, dev), "api 1, bucket 3"; got != expected {
		t.Errorf("dev: expected %q, got %q", expected, got)
	}
	if got, expected := describeTarget(t, destination, prod), "api 2, bucket 3"; got != expected {
		t.Errorf("prod: expected %q, got %q", expected, got)
	}
	if got, expected := describeTarget(t, destination, staging), "api 4, bucket 3"; got != expected {
		t.Errorf("staging: expected %q, got %q", expected, got)
	}
}

// nemo status and nemo stack ls read the target of the last command.
func TestCopyRecordsKeepsTheSelectedTarget(t *testing.T) {
	dev := records.TargetID{Kind: "swarm", ID: "dev"}
	prod := records.TargetID{Kind: "swarm", ID: "prod"}
	staging := records.TargetID{Kind: "swarm", ID: "staging"}
	for range 20 {
		source := memory.New(newDocument(t, dev, installedVersions{
			dev:  {"api": "1"},
			prod: {"api": "2"},
		}))
		destination := memory.New(newDocument(t, staging, installedVersions{
			staging: {"api": "4"},
		}))
		if err := store.CopyRecords(t.Context(), newStore(source), newStore(destination), records.TargetID{}); err != nil {
			t.Fatal(err)
		}
		copiedRecords, err := newStore(destination).Load(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := copiedRecords.Installations["api"].TargetID(); got != dev {
			t.Fatalf("expected the installations of %s, got those of %s", dev, got)
		}
	}
}

// Nothing is installed on the other target of the source: an install is not
// finished there. nemo needs its records to find how it ended.
func TestCopyRecordsWithPendingRunOnOtherTarget(t *testing.T) {
	const sourceDocument = `{"schemaVersion":1,"name":"shop","installations":{},"otherTargets":{"swarm b":{"installations":{"api":{"pendingRun":{"id":"01","action":"install","target":{"kind":"swarm","id":"b"}}}}}}}`
	const destinationDocument = `{"schemaVersion":1,"name":"shop","installations":{}}`
	destination := memory.New([]byte(destinationDocument))

	err := store.CopyRecords(t.Context(), newStore(memory.New([]byte(sourceDocument))), newStore(destination), records.TargetID{})
	if err != nil {
		t.Fatal(err)
	}

	destinationRecords, err := records.Decode("shop", destination.Document())
	if err != nil {
		t.Fatal(err)
	}
	runs, _ := destinationRecords.ListRuns("api")
	if len(runs) != 1 || runs[0].ID != "01" {
		t.Errorf("expected the run 01 of api, got %+v", runs)
	}
}
