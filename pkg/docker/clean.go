package docker

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/pkg/installer"
)

// Clean removes the images and the volumes the cleaning names from the
// daemon, but those a container uses, running or stopped.
func (docker *Client) Clean(ctx context.Context, cleaning installer.Cleaning) (installer.Cleaned, error) {
	var cleaned installer.Cleaned
	if err := docker.waitGone(ctx, cleaning.Gone); err != nil {
		return cleaned, err
	}
	listed, err := docker.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return cleaned, fmt.Errorf("listing images: %w", err)
	}
	stale, err := staleReferences(listed.Items, cleaning)
	if err != nil {
		return cleaned, err
	}
	for _, name := range stale {
		_, err := docker.api.ImageRemove(ctx, name, client.ImageRemoveOptions{PruneChildren: true})
		switch {
		case err == nil:
			cleaned.Removed = append(cleaned.Removed, name)
		case IsNotFound(err):
		case IsInUse(err):
			cleaned.InUse = append(cleaned.InUse, name)
		default:
			return cleaned, fmt.Errorf("removing image %s: %w", name, err)
		}
	}
	for _, name := range cleaning.Volumes {
		existing, err := docker.VolumeFind(ctx, name)
		switch {
		case err != nil:
			return cleaned, err
		case existing == nil:
			continue
		case !Owns(existing.Labels, cleaning.VolumeLabels):
			cleaned.NotOwned = append(cleaned.NotOwned, name)
			continue
		}
		_, err = docker.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
		switch {
		case err == nil:
			cleaned.Removed = append(cleaned.Removed, name)
		case IsNotFound(err):
		case IsInUse(err):
			cleaned.InUse = append(cleaned.InUse, name)
		default:
			return cleaned, fmt.Errorf("removing volume %s: %w", name, err)
		}
	}
	return cleaned, nil
}

// waitGone waits until no container carries the labels, two minutes at
// most: what one still holds is then kept, and said so.
func (docker *Client) waitGone(ctx context.Context, labels map[string]string) error {
	if len(labels) == 0 {
		return nil
	}
	filters := client.Filters{}
	for key, value := range labels {
		filters = filters.Add("label", key+"="+value)
	}
	deadline := time.Now().Add(goneTimeout)
	for time.Now().Before(deadline) {
		listed, err := docker.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filters})
		if err != nil {
			return fmt.Errorf("listing the containers to wait for: %w", err)
		}
		if len(listed.Items) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil
}

// goneTimeout bounds the wait for the containers of an installation to go.
var goneTimeout = 2 * time.Minute

// staleReferences are the references, tags and digests, by which the images
// of the cleaned repositories are known in those repositories, but those of
// an image with a digest kept for one of them: a digest names the image,
// whichever repository lists it. Removing them all removes such an image,
// unless another repository knows it too.
func staleReferences(images []image.Summary, cleaning installer.Cleaning) ([]string, error) {
	repositories := map[string]bool{}
	for _, name := range cleaning.Repositories {
		named, err := reference.ParseNormalizedNamed(name)
		if err != nil {
			return nil, fmt.Errorf("repository %s: %w", name, err)
		}
		repositories[named.Name()] = true
	}
	loaded := map[string]bool{}
	for _, name := range cleaning.Loaded {
		named, err := reference.ParseNormalizedNamed(name)
		if err != nil {
			return nil, fmt.Errorf("loaded repository %s: %w", name, err)
		}
		loaded[named.Name()] = true
	}
	keep := map[string]bool{}
	for _, name := range cleaning.Keep {
		named, err := reference.ParseNormalizedNamed(name)
		if err != nil {
			return nil, fmt.Errorf("image to keep %s: %w", name, err)
		}
		keep[named.String()] = true
	}

	var stale []string
	for _, summary := range images {
		var digests []string
		for _, name := range summary.RepoDigests {
			if named, err := reference.ParseNormalizedNamed(name); err == nil {
				if digested, ok := named.(reference.Digested); ok {
					digests = append(digests, digested.Digest().String())
				}
			}
		}
		for _, name := range summary.RepoTags {
			if dgst, ok := loadedDigest(name, loaded); ok {
				digests = append(digests, dgst.String())
			}
		}
		var cleaned []string
		kept := false
		for _, name := range slices.Concat(summary.RepoDigests, summary.RepoTags) {
			named, err := reference.ParseNormalizedNamed(name)
			if err != nil || !repositories[named.Name()] {
				continue
			}
			if _, ours := loadedDigest(name, loaded); loaded[named.Name()] && !ours {
				continue
			}
			for _, digest := range digests {
				kept = kept || keep[named.Name()+"@"+digest]
			}
			cleaned = append(cleaned, named.String())
		}
		if !kept {
			stale = append(stale, cleaned...)
		}
	}
	// The containerd image store lists a digested reference among the tags too.
	slices.Sort(stale)
	return slices.Compact(stale), nil
}

// loadedDigest is the digest of a tag nemo gave an image it loaded into one
// of the loaded repositories.
func loadedDigest(name string, loaded map[string]bool) (digest.Digest, bool) {
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil || !loaded[named.Name()] {
		return "", false
	}
	tagged, ok := named.(reference.Tagged)
	if !ok {
		return "", false
	}
	return installer.LoadedDigest(tagged.Tag())
}
