package build

import (
	"cmp"
	"context"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/pkg/errdefs"
)

// addServiceImages adds the image of each service, by its digest. A given image
// that no service has is a mistake too: its name may be mistyped.
func (b *bundleBuilder) addServiceImages(ctx context.Context, project *types.Project, givenAddresses map[string]string, resolveImage ImageResolver) {
	b.bundle.Images = map[string]bundle.Image{}
	for _, serviceName := range slices.Sorted(maps.Keys(project.Services)) {
		place := "services." + serviceName + ".image"
		bundleImageName := project.Services[serviceName].Image
		if bundleImageName == "" {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "required: nemo deploys images, it does not build them"))
			continue
		}
		if strings.Contains(bundleImageName, "$") {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "%s has a variable, but a bundle has the digest of one image: write its name without a variable", bundleImageName))
			b.imageAddresses[bundleImageName] = ""
			continue
		}
		// Several services may have one image. A refused image is added without an
		// address, so that it is reported once.
		if _, ok := b.imageAddresses[bundleImageName]; ok {
			continue
		}
		givenAddress, ok := givenAddresses[bundleImageName]
		if !ok {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "the address of image %[1]s is required: give it with --image %[1]s=docker://REFERENCE or --image %[1]s=oci:PATH", bundleImageName))
			b.imageAddresses[bundleImageName] = ""
			continue
		}
		imageKey, _, _ := strings.Cut(path.Base(bundleImageName), ":")
		otherImage, ok := b.bundle.Images[imageKey]
		if ok {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "images %s and %s would have the same name in the bundle, %s", otherImage.Image, bundleImageName, imageKey))
			b.imageAddresses[bundleImageName] = ""
			continue
		}

		// An image that is not found is added too, for the check above.
		resolvedImage, err := resolveImage(ctx, givenAddress)
		if err != nil {
			b.problems = append(b.problems, errdefs.Diagnostic{
				Severity: errdefs.SeverityError,
				Subject:  place,
				Summary:  err.Error(),
				Kind:     err,
			})
		}
		b.imageAddresses[bundleImageName] = resolvedImage.Address
		b.bundle.Images[imageKey] = bundle.Image{
			BaseImage: bundle.BaseImage{
				ImageType: "docker",
				Image:     bundleImageName,
				Digest:    resolvedImage.Digest,
				Size:      uint64(resolvedImage.Size),
				MediaType: resolvedImage.MediaType,
			},
		}
	}

	for _, bundleImageName := range slices.Sorted(maps.Keys(givenAddresses)) {
		if _, ok := b.imageAddresses[bundleImageName]; !ok {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic("image "+bundleImageName, errdefs.ErrInvalid, "not used by any service"))
		}
	}
}

// addInstallerImage adds the image of gill, by its digest. Its name in the bundle is
// where it was found, or the folder that it was built in, with a tag, which CNAB wants.
func (b *bundleBuilder) addInstallerImage(ctx context.Context, givenAddress string, resolveImage ImageResolver) {
	var bundleImageName string
	layoutPath, isLayout := strings.CutPrefix(givenAddress, "oci:")
	if isLayout {
		folderName, tag, _ := strings.Cut(filepath.Base(layoutPath), ":")
		bundleImageName = strings.TrimSuffix(folderName, ".oci") + ":" + cmp.Or(tag, "latest")
	} else {
		bundleImageName = strings.TrimPrefix(givenAddress, "docker://")
		if !strings.ContainsAny(path.Base(bundleImageName), ":@") {
			bundleImageName += ":latest"
		}
	}

	resolvedImage, err := resolveImage(ctx, givenAddress)
	if err != nil {
		b.problems = append(b.problems, errdefs.Diagnostic{
			Severity: errdefs.SeverityError,
			Subject:  "installer",
			Summary:  err.Error(),
			Kind:     err,
		})
		return
	}
	serviceImageAddress, ok := b.imageAddresses[bundleImageName]
	if ok && serviceImageAddress != resolvedImage.Address {
		b.problems = append(b.problems, errdefs.NewErrorDiagnostic("installer", errdefs.ErrInvalid, "image %s is %s for a service, but %s for the installer", bundleImageName, serviceImageAddress, resolvedImage.Address))
	}
	b.imageAddresses[bundleImageName] = resolvedImage.Address
	b.bundle.InvocationImages = []bundle.InvocationImage{
		{
			BaseImage: bundle.BaseImage{
				ImageType: "docker",
				Image:     bundleImageName,
				Digest:    resolvedImage.Digest,
				Size:      uint64(resolvedImage.Size),
				MediaType: resolvedImage.MediaType,
			},
		},
	}
}
