package editor

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/pkg/target"
)

func TestParseVolumeType(t *testing.T) {
	folderType := newFolderVolumeType("/srv/volumes")
	nfsType := newNFSVolumeType("10.0.0.20", "/exports")
	change := func(volumeType target.VolumeType, change func(*target.VolumeType)) target.VolumeType {
		volumeType.Options = maps.Clone(volumeType.Options)
		provision := *volumeType.Provision
		provision.Volume.Options = maps.Clone(provision.Volume.Options)
		volumeType.Provision = &provision
		change(&volumeType)
		return volumeType
	}
	tests := []struct {
		name         string
		volumeType   target.VolumeType
		expectedKind string
		expectedText string
	}{
		{name: "empty", expectedKind: volumesOfDocker},
		{name: "folder", volumeType: folderType, expectedKind: volumesInFolder, expectedText: "/srv/volumes"},
		{name: "NFS", volumeType: nfsType, expectedKind: volumesOnNFS, expectedText: "10.0.0.20:/exports/"},
		{name: "root of an NFS server", volumeType: newNFSVolumeType("nas", ""), expectedKind: volumesOnNFS, expectedText: "nas:/"},
		{
			name:         "another driver",
			volumeType:   target.VolumeType{VolumeDriver: target.VolumeDriver{Driver: "glusterfs"}},
			expectedKind: volumesOfManifest,
		},
		{
			name:         "folder with another option",
			volumeType:   change(folderType, func(volumeType *target.VolumeType) { volumeType.Options["o"] = "bind,ro" }),
			expectedKind: volumesOfManifest,
		},
		{
			name:         "folder created with another option",
			volumeType:   change(folderType, func(volumeType *target.VolumeType) { volumeType.Provision.Volume.Options["o"] = "bind,ro" }),
			expectedKind: volumesOfManifest,
		},
		{
			name:         "folder created elsewhere",
			volumeType:   change(folderType, func(volumeType *target.VolumeType) { volumeType.Provision.Directory = "{{.Name}}" }),
			expectedKind: volumesOfManifest,
		},
		{
			name:         "NFS with another version",
			volumeType:   change(nfsType, func(volumeType *target.VolumeType) { volumeType.Options["o"] = "addr=10.0.0.20,rw,nfsvers=3" }),
			expectedKind: volumesOfManifest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kind, text := parseVolumeType(tc.volumeType)
			if kind != tc.expectedKind || text != tc.expectedText {
				t.Errorf("expected %s %q, got %s %q", tc.expectedKind, tc.expectedText, kind, text)
			}
		})
	}
}
