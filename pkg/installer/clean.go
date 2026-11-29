package installer

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/pkg/progress"
)

// Cleaning is what the machines of a target should no longer hold once a stack changed: the
// images of its bundles' repositories it no longer runs, and the volumes it
// purged.
type Cleaning struct {
	// Repositories are those of the images to clean: an image of them goes,
	// unless one of its digests is kept.
	Repositories []string
	// Keep are the images to keep, as repository@digest.
	Keep []string
	// Volumes are the volumes to remove, with their data: those that carry
	// the VolumeLabels.
	Volumes      []string
	VolumeLabels map[string]string
	// Gone are the labels of the containers to wait for the end of first:
	// those of the installation, which a machine removes after its manager
	// said they were, and which hold its images and volumes until then.
	Gone map[string]string
}

// Empty tells whether the cleaning names nothing to remove.
func (cleaning Cleaning) Empty() bool {
	return len(cleaning.Repositories) == 0 && len(cleaning.Volumes) == 0
}

// Args are the arguments of gill clean for the cleaning.
func (cleaning Cleaning) Args() []string {
	args := []string{"clean"}
	for _, name := range cleaning.Repositories {
		args = append(args, "--repository", name)
	}
	for _, name := range cleaning.Keep {
		args = append(args, "--keep", name)
	}
	for _, name := range cleaning.Volumes {
		args = append(args, "--volume", name)
	}
	for _, key := range slices.Sorted(maps.Keys(cleaning.VolumeLabels)) {
		args = append(args, "--volume-label", key+"="+cleaning.VolumeLabels[key])
	}
	for _, key := range slices.Sorted(maps.Keys(cleaning.Gone)) {
		args = append(args, "--gone-label", key+"="+cleaning.Gone[key])
	}
	return args
}

// Cleaned says what Clean removed, what it kept because a container uses
// it, and the volumes it kept because they are another's.
type Cleaned struct {
	Removed, InUse, NotOwned []string
}

// ReportCleaned emits an event for each image and volume a machine removed,
// or kept.
func ReportCleaned(events progress.Sink, cleaned Cleaned) {
	for _, name := range cleaned.Removed {
		events.Emit(progress.Event{Group: "clean", Item: name, State: progress.Done, Message: "removed"})
	}
	for _, name := range cleaned.InUse {
		events.Emit(progress.Event{Group: "clean", Item: name, State: progress.Warning, Message: "kept: still in use"})
	}
	for _, name := range cleaned.NotOwned {
		events.Emit(progress.Event{Group: "clean", Item: name, State: progress.Warning, Message: "kept: not this installation's"})
	}
}
