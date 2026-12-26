package orchestratortest

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

type fakeVolume struct {
	volume target.Volume
	id     string
	// stackName is empty for a volume that the user created by hand.
	stackName string
	// installation is empty for a volume that nemo created.
	installation string
}

// AddVolume adds a volume of a stack. If the stack is empty, it is a volume
// that the user created by hand.
func (fake *FakeTarget) AddVolume(stackName string, volume target.Volume) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.volumes[volume.Name] = fakeVolume{
		volume:    volume,
		id:        fake.newID(),
		stackName: stackName,
	}
}

// AddInstallationVolume adds a volume, as if the installer of an installation
// had created it.
func (fake *FakeTarget) AddInstallationVolume(stackName, installation string, volume target.Volume) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.volumes[volume.Name] = fakeVolume{
		volume:       volume,
		id:           fake.newID(),
		stackName:    stackName,
		installation: installation,
	}
}

// AddVolumeWithID adds a volume of a stack with a given ID.
func (fake *FakeTarget) AddVolumeWithID(stackName, id string, volume target.Volume) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.volumes[volume.Name] = fakeVolume{
		volume:    volume,
		id:        id,
		stackName: stackName,
	}
}

// HasVolume reports whether the target has a volume of this name.
func (fake *FakeTarget) HasVolume(volumeName string) bool {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	_, exists := fake.volumes[volumeName]
	return exists
}

// InspectVolumes implements orchestrator.VolumeManager.
func (fake *FakeOrchestrator) InspectVolumes(_ context.Context, volumes []target.Volume) ([]target.VolumeInspection, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	inspections := make([]target.VolumeInspection, len(volumes))
	for i, volume := range volumes {
		foundVolume, exists := fake.volumes[volume.Name]
		if !exists {
			continue
		}
		inspections[i].Exists = true
		if foundVolume.stackName == fake.stackName {
			inspections[i].OwnedByStack = true
			inspections[i].ID = foundVolume.id
			inspections[i].Volume = foundVolume.volume
		}
	}
	return inspections, nil
}

// ListVolumes implements orchestrator.VolumeManager.
func (fake *FakeOrchestrator) ListVolumes(context.Context) ([]target.VolumeSummary, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	var volumes []target.VolumeSummary
	for _, volumeName := range slices.Sorted(maps.Keys(fake.volumes)) {
		if fake.volumes[volumeName].stackName != fake.stackName {
			continue
		}
		volumes = append(volumes, target.VolumeSummary{
			Name:         volumeName,
			Installation: fake.volumes[volumeName].installation,
		})
	}
	return volumes, nil
}

// CreateVolume implements orchestrator.VolumeManager.
func (fake *FakeOrchestrator) CreateVolume(_ context.Context, volume target.Volume) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if volume.Driver == UnknownDriver {
		return fmt.Errorf("volume %s: no driver %s", volume.Name, UnknownDriver)
	}
	if _, exists := fake.volumes[volume.Name]; exists {
		return fmt.Errorf("volume %s: %w", volume.Name, errdefs.ErrAlreadyExists)
	}
	fake.volumes[volume.Name] = fakeVolume{
		volume:    volume,
		id:        fake.newID(),
		stackName: fake.stackName,
	}
	fake.calls = append(fake.calls, "create volume/"+volume.Name)
	return nil
}

// RemoveVolume implements orchestrator.VolumeManager.
func (fake *FakeOrchestrator) RemoveVolume(_ context.Context, volumeName string) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	foundVolume, exists := fake.volumes[volumeName]
	if !exists {
		return nil
	}
	if foundVolume.stackName != fake.stackName {
		return fmt.Errorf("volume %s does not belong to stack %s: %w", volumeName, fake.stackName, errdefs.ErrPrecondition)
	}
	delete(fake.volumes, volumeName)
	fake.calls = append(fake.calls, "remove volume/"+volumeName)
	return nil
}
