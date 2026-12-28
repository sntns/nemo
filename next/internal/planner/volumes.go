package planner

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

// Volume is a volume that installations of the stack share, as their bundles
// declare it and as the target has it.
type Volume struct {
	target.Volume
	// DeclaredBy are the installations whose bundles declare it.
	DeclaredBy []string
	Inspection target.VolumeInspection
}

// MustKeepVolume reports whether an up leaves a volume as the target has it, and gives it
// to the services. It does if its declaration did not change.
//
// It does not if the volume is missing (the up creates it), if it does not belong to the
// stack, and if its declaration changed (both are refused: a volume is never recreated).
func MustKeepVolume(volume Volume) bool {
	if !volume.Inspection.Exists || !volume.Inspection.OwnedByStack {
		return false
	}
	// nemo 0.21 gave no hash to its volumes, and nemo down left them.
	if volume.Inspection.Volume.Hash == "" {
		return len(listVolumeChanges(volume)) == 0
	}
	return volume.Inspection.Volume.Hash == volume.Hash
}

// planVolumes plans the volumes that the bundles declare and that are missing.
// It refuses one whose declaration changed.
func (p *planner) planVolumes() {
	declaredBy := map[string][]string{}
	for _, volume := range p.input.Volumes {
		nodeID := plan.NodeID(plan.KindVolume, volume.Name)
		firstInstallations, isDeclaredTwice := declaredBy[volume.Name]
		if isDeclaredTwice {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrInvalid, "%s and %s declare this volume with different settings", strings.Join(firstInstallations, ", "), strings.Join(volume.DeclaredBy, ", ")))
			continue
		}
		declaredBy[volume.Name] = volume.DeclaredBy
		if volume.Inspection.UnsupportedError != nil {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, volume.Inspection.UnsupportedError, "%v", volume.Inspection.UnsupportedError))
		}
		if volume.Inspection.Exists && !volume.Inspection.OwnedByStack {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrPrecondition, "this volume already exists but does not belong to stack %s: remove it, or give another name to the volume of the stack", p.input.Stack))
			continue
		}
		if MustKeepVolume(volume) {
			if !maps.Equal(volume.Inspection.Volume.Labels, volume.Labels) {
				p.warnings = append(p.warnings, errdefs.Diagnostic{
					Severity: errdefs.SeverityWarning,
					Subject:  nodeID,
					Summary:  "the labels changed, but the volume keeps its former ones, because Docker cannot change the labels of a volume",
				})
			}
			continue
		}
		if volume.Inspection.Exists {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrPrecondition, "the declaration changed (%s), but nemo never recreates a volume, because its data would be lost", describeVolumeChange(volume)).
				WithDetail("Restore the previous declaration, or declare a volume with another name and move the data to it."))
			continue
		}
		p.nodes[nodeID] = &plan.Node{
			ID:     nodeID,
			Kind:   plan.KindVolume,
			Name:   volume.Name,
			Action: plan.ActionCreate,
			Causes: []plan.Cause{{Code: plan.CauseMissing}},
			Object: &plan.Object{
				Kind:       plan.KindVolume,
				Name:       volume.Name,
				Hash:       volume.Hash,
				Driver:     volume.Driver,
				Options:    volume.Options,
				Labels:     volume.Labels,
				DeclaredBy: volume.DeclaredBy,
			},
		}
	}
}

// describeVolumeChange says what differs between a volume as it is and as it is
// declared.
func describeVolumeChange(volume Volume) string {
	changes := listVolumeChanges(volume)
	if len(changes) == 0 {
		return "other settings"
	}
	return strings.Join(changes, "; ")
}

// listVolumeChanges returns the driver and the options that differ between a volume as it
// is and as it is declared.
func listVolumeChanges(volume Volume) []string {
	formerVolume := volume.Inspection.Volume
	var changes []string
	if formerVolume.Driver != volume.Driver {
		changes = append(changes, fmt.Sprintf("driver %q, now %q", formerVolume.Driver, volume.Driver))
	}
	options := slices.Collect(maps.Keys(formerVolume.Options))
	options = slices.AppendSeq(options, maps.Keys(volume.Options))
	slices.Sort(options)
	for _, option := range slices.Compact(options) {
		if formerVolume.Options[option] != volume.Options[option] {
			changes = append(changes, fmt.Sprintf("option %s %q, now %q", option, formerVolume.Options[option], volume.Options[option]))
		}
	}
	return changes
}

// planVolumeRemovals plans the removal of the volumes that a down asks to remove. A
// volume that nemo created stays as long as an installation of the stack does.
func (p *planner) planVolumeRemovals() {
	isStackInstalled := false
	for installationName := range p.recordedInstallations {
		if p.isInstalledAfterPlan(installationName) {
			isStackInstalled = true
		}
	}
	for _, volume := range p.input.RemovableVolumes {
		if volume.Installation == "" && isStackInstalled {
			continue
		}
		if volume.Installation != "" && (p.isInstalledAfterPlan(volume.Installation) || !isRequested(p.input.Request, volume.Installation)) {
			continue
		}
		nodeID := plan.NodeID(plan.KindVolume, volume.Name)
		p.nodes[nodeID] = &plan.Node{
			ID:     nodeID,
			Kind:   plan.KindVolume,
			Name:   volume.Name,
			Action: plan.ActionRemove,
			Causes: []plan.Cause{{Code: plan.CauseRequested}},
			Object: &plan.Object{
				Kind: plan.KindVolume,
				Name: volume.Name,
			},
		}
	}
}
