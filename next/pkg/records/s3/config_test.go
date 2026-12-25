package s3_test

import (
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/s3"
)

func TestParseConfig(t *testing.T) {
	location, err := records.ParseLocation("s3://example-state/nemo?region=eu-west-1&endpoint=https://s3.example.com&use_path_style=true&profile=ops")
	if err != nil {
		t.Fatal(err)
	}
	config, err := s3.ParseConfig(location.WithStackName("shop"))
	if err != nil {
		t.Fatal(err)
	}
	expected := s3.Config{
		Bucket:       "example-state",
		Prefix:       "nemo/shop",
		Region:       "eu-west-1",
		Endpoint:     "https://s3.example.com",
		Profile:      "ops",
		UsePathStyle: true,
	}
	if config != expected {
		t.Fatalf("expected %+v, got %+v", expected, config)
	}
}

func TestParseConfigErrors(t *testing.T) {
	tests := []struct {
		name        string
		rawLocation string
	}{
		{name: "secret key", rawLocation: "s3://b/p?secret_key=x"},
		{name: "access key", rawLocation: "s3://b/p?access_key=x"},
		{name: "unknown setting", rawLocation: "s3://b/p?bucket_region=x"},
		{name: "invalid boolean", rawLocation: "s3://b/p?use_path_style=maybe"},
		{name: "no bucket", rawLocation: "s3:///p"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			location, err := records.ParseLocation(tc.rawLocation)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s3.ParseConfig(location.WithStackName("shop")); !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected an ErrInvalid, got %v", err)
			}
		})
	}
}

func TestOpenWithoutClient(t *testing.T) {
	location, err := records.ParseLocation("s3://b/p?region=eu-west-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s3.Open(location); !errors.Is(err, errdefs.ErrNotImplemented) {
		t.Fatalf("expected an ErrNotImplemented, got %v", err)
	}
}
