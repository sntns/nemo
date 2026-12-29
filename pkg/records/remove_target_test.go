package records_test

import (
	"reflect"
	"testing"

	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// The stack would be listed with the last command of a target that it does not have
// any more.
func TestRemoveTargetForgetsItsLastOperation(t *testing.T) {
	dev := records.TargetID{Kind: "swarm", ID: "dev"}
	prod := records.TargetID{Kind: "swarm", ID: "prod"}
	newStackRecords := func() *records.StackRecords {
		stackRecords := &records.StackRecords{
			Installations: map[string]*records.Installation{
				"api": {LastAppliedRun: records.Run{Action: records.ActionInstall, Status: records.Succeeded, Target: dev}},
			},
			LastOperation: records.Operation{Name: "up", User: "ana"},
			Addresses: map[string]target.Address{
				"swarm dev":  {Host: "ssh://dev"},
				"swarm prod": {Host: "ssh://prod"},
			},
		}
		stackRecords.SelectTarget(prod)
		stackRecords.Installations["api"] = &records.Installation{
			LastAppliedRun: records.Run{Action: records.ActionInstall, Status: records.Succeeded, Target: prod},
		}
		stackRecords.LastOperation = records.Operation{Name: "down", User: "bob"}
		return stackRecords
	}

	t.Run("the selected target", func(t *testing.T) {
		stackRecords := newStackRecords()
		stackRecords.RemoveTarget(prod)
		if stackRecords.LastOperation != (records.Operation{}) {
			t.Errorf("expected no last operation, got %+v", stackRecords.LastOperation)
		}
		stackRecords.SelectTarget(dev)
		if stackRecords.LastOperation.User != "ana" {
			t.Errorf("expected the last operation of dev, got %+v", stackRecords.LastOperation)
		}
	})

	t.Run("another target", func(t *testing.T) {
		stackRecords := newStackRecords()
		stackRecords.RemoveTarget(dev)
		if stackRecords.LastOperation.User != "bob" {
			t.Errorf("expected the last operation of prod, got %+v", stackRecords.LastOperation)
		}
		if len(stackRecords.Addresses) != 1 || stackRecords.Addresses["swarm prod"].Host != "ssh://prod" {
			t.Errorf("expected only the address of prod, got %v", stackRecords.Addresses)
		}
	})

	t.Run("a target that the stack does not have", func(t *testing.T) {
		stackRecords := newStackRecords()
		stackRecords.RemoveTarget(records.TargetID{Kind: "swarm", ID: "test"})
		if !reflect.DeepEqual(stackRecords, newStackRecords()) {
			t.Errorf("expected the records unchanged, got %+v", stackRecords)
		}
	})
}
