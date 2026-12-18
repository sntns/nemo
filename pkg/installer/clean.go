package installer

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/pkg/progress"
)

// Cleaning is what the machines of a target should no longer hold once a stack changed: the
// images of its bundles' repositories it no longer runs, and the volumes it
// purged.
type Cleaning struct {
	// Repositories are those of the images to clean: an image of them goes,
	// unless one of its digests is kept.
	Repositories []string
	// Loaded are those of them the images were loaded into under their own
	// name, which another may pull images into too: only the tags nemo gave
	// go, the images loaded before.
	Loaded []string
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
	for _, name := range cleaning.Loaded {
		args = append(args, "--loaded", name)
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

// LoadedTag is the tag of an image loaded under its own name: its digest, so
// that what runs changes with the content, without a registry to resolve it.
func LoadedTag(dgst digest.Digest) string {
	return dgst.Algorithm().String() + "-" + dgst.Encoded()
}

// LoadedDigest is the digest a LoadedTag carries, if the tag is one.
func LoadedDigest(tag string) (digest.Digest, bool) {
	algorithm, encoded, found := strings.Cut(tag, "-")
	if !found {
		return "", false
	}
	dgst := digest.NewDigestFromEncoded(digest.Algorithm(algorithm), encoded)
	return dgst, dgst.Validate() == nil
}

// Cleaned says what Clean removed, what it kept because a container uses
// it, and the volumes it kept because they are another's.
type Cleaned struct {
	Removed, InUse, NotOwned []string
}

// cleaning names what the machines of the target hold of the bundle that the
// installation no longer runs: the images of the bundle's repositories but
// those of this version, and with purge all of them. The bundle's images are
// those nemo copied with it, where its relocation map puts them: an image it
// names where nemo did not copy it, a public one, is not the bundle's, and
// another installation may run it. An image loaded into the target's Docker
// under its own name shares its repository with those others pull: only the
// tags nemo gave go there. A repository is left alone when one of the bundle's
// images in it comes without its digest: its current version can't be told
// from the others.
func (operation Operation) cleaning(purge bool) Cleaning {
	images := []bundle.BaseImage{}
	if len(operation.Bundle.InvocationImages) > 0 {
		images = append(images, operation.Bundle.InvocationImages[0].BaseImage)
	}
	for _, key := range slices.Sorted(maps.Keys(operation.Bundle.Images)) {
		images = append(images, operation.Bundle.Images[key].BaseImage)
	}

	current := map[string][]string{}
	undigested := map[string]bool{}
	loaded := map[string]bool{}
	for _, image := range images {
		name, ok := operation.Relocation[image.Image]
		if !ok {
			continue
		}
		named, err := reference.ParseNormalizedNamed(name)
		if err != nil {
			continue
		}
		repository := named.Name()
		if tagged, ok := named.(reference.Tagged); ok && image.Digest != "" && tagged.Tag() == LoadedTag(digest.Digest(image.Digest)) {
			loaded[repository] = true
		}
		digested, ok := named.(reference.Digested)
		switch {
		case ok:
			current[repository] = append(current[repository], reference.TrimNamed(named).Name()+"@"+digested.Digest().String())
		case image.Digest != "":
			pinned, err := reference.WithDigest(reference.TrimNamed(named), digest.Digest(image.Digest))
			if err != nil {
				undigested[repository] = true
				continue
			}
			current[repository] = append(current[repository], pinned.String())
		default:
			undigested[repository] = true
		}
	}

	var cleaning Cleaning
	for _, repository := range slices.Sorted(maps.Keys(current)) {
		if undigested[repository] {
			continue
		}
		cleaning.Repositories = append(cleaning.Repositories, repository)
		if loaded[repository] {
			cleaning.Loaded = append(cleaning.Loaded, repository)
		}
		if !purge {
			cleaning.Keep = append(cleaning.Keep, current[repository]...)
		}
	}
	return cleaning
}

// clean has the orchestrator clean the machines of the target. A machine left
// uncleaned is a warning: the action itself went through.
func clean(ctx context.Context, orchestrator Orchestrator, project *Project, cleaning Cleaning, purge bool, events progress.Sink) {
	if err := orchestrator.Clean(ctx, project, cleaning, purge, events); err != nil {
		events.Emit(progress.Event{Group: "clean", State: progress.Warning, Message: err.Error()})
	}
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
