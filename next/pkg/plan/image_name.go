package plan

import (
	"fmt"
	"strings"
)

// shortDigestLength is the number of characters of a digest that are printed, as
// in docker ps.
const shortDigestLength = 12

// ShortenImageDigest returns an image name@digest with only the first characters
// of the digest.
func ShortenImageDigest(imageName string) string {
	repository, digest, _ := strings.Cut(imageName, "@")
	algorithm, hexDigest, ok := strings.Cut(digest, ":")
	if !ok || len(hexDigest) <= shortDigestLength {
		return imageName
	}
	return repository + "@" + algorithm + ":" + hexDigest[:shortDigestLength]
}

// ImageNameFormatter formats the images that a message prints. An image is
// written name@digest. FormatImage returns its name, or its name with a short
// digest if several of the images have the same name.
//
// The map has the digests of the images, by name.
type ImageNameFormatter map[string]map[string]bool

// AddImage adds an image of the message. Call it for all the images before the
// first call of FormatImage.
func (f ImageNameFormatter) AddImage(imageName string) {
	repository, digest, _ := strings.Cut(imageName, "@")
	if f[repository] == nil {
		f[repository] = map[string]bool{}
	}
	f[repository][digest] = true
}

// FormatImage returns the text of an image.
func (f ImageNameFormatter) FormatImage(imageName string) string {
	repository, _, _ := strings.Cut(imageName, "@")
	if len(f[repository]) > 1 {
		return ShortenImageDigest(imageName)
	}
	return repository
}

// FormatImageCount returns the text of a number of images, such as "1 image" or
// "12 images".
func FormatImageCount(imageCount int) string {
	if imageCount == 1 {
		return "1 image"
	}
	return fmt.Sprintf("%d images", imageCount)
}
