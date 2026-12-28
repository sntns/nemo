package s3_test

import (
	"errors"
	"strings"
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
		{name: "token", rawLocation: "s3://b/p?token=x"},
		{name: "session token", rawLocation: "s3://b/p?session_token=x"},
		{name: "user of the endpoint", rawLocation: "s3://b/p?endpoint=https://ops:hunter2@s3.example.com"},
		{name: "endpoint that is no URL", rawLocation: "s3://b/p?endpoint=http://ops:hunter2@[bad"},
		{name: "endpoint without a host", rawLocation: "s3://b/p?endpoint=https:///state"},
		{name: "endpoint without a scheme", rawLocation: "s3://b/p?endpoint=s3.example.com"},
		{name: "endpoint of another scheme", rawLocation: "s3://b/p?endpoint=ftp://s3.example.com"},
		{name: "settings that cannot be read", rawLocation: "s3://b/p?region=eu-west-1;secret_key=hunter2"},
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
			_, err = s3.ParseConfig(location.WithStackName("shop"))
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected an ErrInvalid, got %v", err)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("expected no password in the error, got %v", err)
			}
		})
	}
}
