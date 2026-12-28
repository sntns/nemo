package records

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Location is the place of records: a folder or a URL.
type Location struct {
	Scheme string
	// Path is the folder, for the scheme file.
	Path string
	// URL is set for every other scheme.
	URL *url.URL
}

func (l Location) String() string {
	if l.URL != nil {
		return l.URL.String()
	}
	return l.Path
}

// ParseLocation parses an absolute folder or a URL. Its errors never show the
// URL, because it may contain a password.
func ParseLocation(rawLocation string) (Location, error) {
	if !strings.Contains(rawLocation, "://") {
		if !filepath.IsAbs(rawLocation) {
			return Location{}, errdefs.Errorf(errdefs.ErrInvalid, "records %q: the path of the folder must be absolute", rawLocation)
		}
		return Location{Scheme: "file", Path: filepath.Clean(rawLocation)}, nil
	}

	parsedURL, err := url.Parse(rawLocation)
	if err != nil {
		return Location{}, errdefs.Errorf(errdefs.ErrInvalid, "records: the location is not a valid URL")
	}
	if parsedURL.User != nil {
		return Location{}, errdefs.Errorf(errdefs.ErrInvalid, "records: credentials are not allowed in the location, give them in the environment")
	}
	if parsedURL.Scheme == "file" {
		return Location{}, errdefs.Errorf(errdefs.ErrInvalid, "records: write the path of the folder, without file://")
	}
	return Location{Scheme: parsedURL.Scheme, URL: parsedURL}, nil
}

// WithStackName returns the location of the records of one stack:
// s3://bucket/prefix becomes s3://bucket/prefix/shop.
func (l Location) WithStackName(stackName string) Location {
	if l.URL == nil {
		return Location{Scheme: l.Scheme, Path: filepath.Join(l.Path, stackName)}
	}
	stackURL := *l.URL
	stackURL.Path = strings.TrimSuffix(stackURL.Path, "/") + "/" + stackName
	return Location{Scheme: l.Scheme, URL: &stackURL}
}
