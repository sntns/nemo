package target_test

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/pkg/target"
)

func TestVolumeTypeValidate(t *testing.T) {
	tests := []struct {
		name          string
		volumeType    target.VolumeType
		expectedError string
	}{
		{
			name:       "no directory to create",
			volumeType: target.VolumeType{},
		},
		{
			name: "a directory to create",
			volumeType: target.VolumeType{
				Provision: &target.VolumeProvision{Directory: "{{.Stack}}"},
			},
		},
		{
			name: "a directory to create that has no name",
			volumeType: target.VolumeType{
				Provision: &target.VolumeProvision{},
			},
			expectedError: "provision: (directory: cannot be blank.).",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.volumeType.Validate()
			if tc.expectedError == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

func TestVolumeTypeRender(t *testing.T) {
	volumeType := target.VolumeType{
		VolumeDriver: target.VolumeDriver{
			Driver: "local",
			Options: map[string]string{
				"o":      `addr=nas{{AppendJoin .Options ","}}`,
				"device": ":/export/{{.Stack}}/{{.Name}}",
			},
		},
		Provision: &target.VolumeProvision{
			Directory: "{{.Stack}}/{{.Name}}",
			Volume:    target.VolumeDriver{Driver: "nfs"},
		},
	}
	tests := []struct {
		name           string
		options        []string
		expectedOption string
	}{
		{
			name:           "no option of the bundle",
			options:        nil,
			expectedOption: "addr=nas",
		},
		{
			name:           "two options of the bundle",
			options:        []string{"ro", "soft"},
			expectedOption: "addr=nas,ro,soft",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			renderedType, err := volumeType.Render("shop", "data", tc.options)
			if err != nil {
				t.Fatal(err)
			}
			expectedOptions := map[string]string{
				"o":      tc.expectedOption,
				"device": ":/export/shop/data",
			}
			if !maps.Equal(renderedType.Options, expectedOptions) {
				t.Errorf("expected the options %q, got %q", expectedOptions, renderedType.Options)
			}
			if renderedType.Provision.Directory != "shop/data" {
				t.Errorf("expected the directory shop/data, got %s", renderedType.Provision.Directory)
			}
			if renderedType.Provision.Volume.Driver != "nfs" {
				t.Errorf("expected the driver nfs of the storage, got %s", renderedType.Provision.Volume.Driver)
			}
		})
	}
}

func TestVolumeTypeRenderError(t *testing.T) {
	tests := []struct {
		name          string
		volumeType    target.VolumeType
		expectedError string
	}{
		{
			name:          "the driver",
			volumeType:    target.VolumeType{VolumeDriver: target.VolumeDriver{Driver: "{{.Region}}"}},
			expectedError: `driver: template: :1:2: executing "" at <.Region>: map has no entry for key "Region"`,
		},
		{
			name: "an option",
			volumeType: target.VolumeType{
				VolumeDriver: target.VolumeDriver{Options: map[string]string{"o": "{{.Region}}"}},
			},
			expectedError: `options.o: template: :1:2: executing "" at <.Region>: map has no entry for key "Region"`,
		},
		{
			name: "the directory to create",
			volumeType: target.VolumeType{
				Provision: &target.VolumeProvision{Directory: "{{.Region}}"},
			},
			expectedError: `provision.directory: template: :1:2: executing "" at <.Region>: map has no entry for key "Region"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.volumeType.Render("shop", "data", nil)
			if err == nil || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}
