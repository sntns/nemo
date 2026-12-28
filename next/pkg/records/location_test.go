package records_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestParseLocationErrorHidesCredentials(t *testing.T) {
	for _, rawLocation := range []string{
		"s3://AKIAKEY:s3cr3t@bucket/shop",
		"s3://AKIAKEY:s3cr3t%zz@bucket/shop",
		"s3://AKIAKEY:s3cr3t@bucket:port/shop",
		"s3://AKIAKEY:s3cr3t/more@bucket/shop",
	} {
		t.Run(rawLocation, func(t *testing.T) {
			_, err := records.ParseLocation(rawLocation)
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected an ErrInvalid, got %v", err)
			}
			if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "AKIAKEY") {
				t.Errorf("expected no credential in the error, got %v", err)
			}
		})
	}
}

// A relative folder would change with the folder that nemo runs in.
func TestParseLocationRelativeFolder(t *testing.T) {
	for _, rawLocation := range []string{"records", "./records", "../records", "~/records", ""} {
		t.Run(rawLocation, func(t *testing.T) {
			location, err := records.ParseLocation(rawLocation)
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected an ErrInvalid, got %v and %v", location, err)
			}
		})
	}
}

func TestParseLocationFileURL(t *testing.T) {
	_, err := records.ParseLocation("file:///var/nemo")
	if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), "write the path of the folder, without file://") {
		t.Errorf("expected an ErrInvalid that asks for a path, got %v", err)
	}
}

func TestLocationWithStackName(t *testing.T) {
	folder := t.TempDir()
	tests := []struct {
		name        string
		rawLocation string
		expected    string
	}{
		{name: "folder", rawLocation: folder, expected: filepath.Join(folder, "shop")},
		{name: "bucket", rawLocation: "s3://bucket/prefix?region=gra", expected: "s3://bucket/prefix/shop?region=gra"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			location, err := records.ParseLocation(tc.rawLocation)
			if err != nil {
				t.Fatal(err)
			}
			if got := location.WithStackName("shop").String(); got != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, got)
			}
		})
	}
}
