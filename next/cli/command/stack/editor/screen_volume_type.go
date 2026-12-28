package editor

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// The kinds of volume types that the editor can write.
const (
	volumesOfDocker   = "docker"
	volumesInFolder   = "folder"
	volumesOnNFS      = "nfs"
	volumesOfManifest = "manifest"
)

var volumeKindHelps = map[string]string{
	volumesOfDocker:   "docker: volumes that Docker keeps, on each machine.",
	volumesInFolder:   "folder: each volume is a folder of the machine, in the one that you give.",
	volumesOnNFS:      "nfs: each volume is a folder of an NFS server.",
	volumesOfManifest: "manifest: as the manifest says it now.",
}

type volumeTypeScreen struct {
	sourceField
	draft    *draft
	typeName string
}

func newVolumeTypeScreen(d *draft, typeName string) *volumeTypeScreen {
	volumeKinds := []sourceKind{
		{key: volumesOfDocker},
		{key: volumesInFolder, textLabel: "Folder", placeholder: "/srv/volumes"},
		{key: volumesOnNFS, textLabel: "Export", placeholder: "10.0.0.20:/exports"},
	}
	usedKind, text := parseVolumeType(d.manifest.Target.Volumes[typeName])
	if usedKind == volumesOfManifest {
		volumeKinds = append(volumeKinds, sourceKind{key: volumesOfManifest})
	}
	return &volumeTypeScreen{
		sourceField: newSourceField("Kind", volumeKinds, usedKind, text),
		draft:       d,
		typeName:    typeName,
	}
}

func (s *volumeTypeScreen) Title() string {
	return "What are the volumes of type " + s.typeName + " on this target?"
}

func (s *volumeTypeScreen) Description() string {
	var helps []string
	for _, kind := range s.kinds {
		helps = append(helps, volumeKindHelps[kind.key])
	}
	return strings.Join(helps, " ")
}

func (s *volumeTypeScreen) Save() error {
	_, isGiven := s.draft.manifest.Target.Volumes[s.typeName]
	if isGiven && !s.isChanged() {
		return nil
	}

	var volumeType target.VolumeType
	switch s.kind().key {
	case volumesInFolder:
		if !path.IsAbs(s.text()) || path.Clean(s.text()) == "/" {
			return errors.New("expected the absolute path of a folder, such as /srv/volumes")
		}
		volumeType = newFolderVolumeType(path.Clean(s.text()))
	case volumesOnNFS:
		server, exportPath, isExport := strings.Cut(s.text(), ":")
		if !isExport || server == "" || strings.ContainsAny(server, ", ") || !path.IsAbs(exportPath) {
			return errors.New("expected SERVER:/PATH, such as 10.0.0.20:/exports")
		}
		volumeType = newNFSVolumeType(server, strings.TrimSuffix(path.Clean(exportPath), "/"))
	}

	if s.draft.manifest.Target.Volumes == nil {
		s.draft.manifest.Target.Volumes = map[string]target.VolumeType{}
	}
	s.draft.manifest.Target.Volumes[s.typeName] = volumeType
	return nil
}

// listVolumeTypes returns the volume types that the bundles use and those of the manifest.
func (d *draft) listVolumeTypes() []string {
	volumeTypes := map[string]bool{}
	for typeName := range d.manifest.Target.Volumes {
		volumeTypes[typeName] = true
	}
	for _, installation := range d.manifest.Installations {
		bundleInfo := d.findBundle(installation)
		if bundleInfo == nil {
			continue
		}
		for volumeName, typeName := range bundleInfo.VolumeTypes {
			if !hasOwnDriver(d.manifest.Volumes[volumeName]) {
				volumeTypes[typeName] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(volumeTypes))
}

// hasOwnDriver is true if the manifest says how the volume is made, or that it exists: nemo
// up then does not look at its type.
func hasOwnDriver(volume manifest.Volume) bool {
	isExternal := volume.External != nil && *volume.External
	return isExternal || volume.Driver != "" || len(volume.Options) > 0
}

// volumeFolder is the folder of a volume in the storage. nemo creates it before the volume.
const volumeFolder = "{{.Stack}}/{{.Name}}"

func newFolderVolumeType(folder string) target.VolumeType {
	return target.VolumeType{
		VolumeDriver: newBindDriver(folder + "/" + volumeFolder),
		Provision: &target.VolumeProvision{
			Directory: volumeFolder,
			Volume:    newBindDriver(folder),
		},
	}
}

func newBindDriver(folder string) target.VolumeDriver {
	return target.VolumeDriver{
		Driver: "local",
		Options: map[string]string{
			"type":   "none",
			"o":      "bind",
			"device": folder,
		},
	}
}

func newNFSVolumeType(server, exportPath string) target.VolumeType {
	mountOptions := "addr=" + server + nfsMountOptions
	return target.VolumeType{
		VolumeDriver: newNFSDriver(mountOptions+`{{AppendJoin .Options ","}}`, exportPath+"/"+volumeFolder),
		Provision: &target.VolumeProvision{
			Directory: volumeFolder,
			Volume:    newNFSDriver(mountOptions, exportPath+"/"),
		},
	}
}

// nfsMountOptions are the options of the mount after the address of the server.
const nfsMountOptions = ",rw,nfsvers=4"

func newNFSDriver(mountOptions, exportPath string) target.VolumeDriver {
	return target.VolumeDriver{
		Driver: "local",
		Options: map[string]string{
			"type":   "nfs",
			"o":      mountOptions,
			"device": ":" + exportPath,
		},
	}
}

// parseVolumeType returns the kind of a volume type, and the text that it was written with.
// The kind is volumesOfManifest for a type that the editor cannot write.
func parseVolumeType(volumeType target.VolumeType) (kind, text string) {
	if isSameVolumeType(volumeType, target.VolumeType{}) {
		return volumesOfDocker, ""
	}
	if volumeType.Provision == nil {
		return volumesOfManifest, ""
	}

	storageOptions := volumeType.Provision.Volume.Options
	folder := storageOptions["device"]
	if isSameVolumeType(volumeType, newFolderVolumeType(folder)) {
		return volumesInFolder, folder
	}
	server := strings.TrimSuffix(strings.TrimPrefix(storageOptions["o"], "addr="), nfsMountOptions)
	exportPath := strings.TrimSuffix(strings.TrimPrefix(storageOptions["device"], ":"), "/")
	if isSameVolumeType(volumeType, newNFSVolumeType(server, exportPath)) {
		return volumesOnNFS, server + ":" + exportPath + "/"
	}
	return volumesOfManifest, ""
}

func isSameVolumeType(a, b target.VolumeType) bool {
	if a.Driver != b.Driver || !maps.Equal(a.Options, b.Options) {
		return false
	}
	if a.Provision == nil || b.Provision == nil {
		return a.Provision == b.Provision
	}
	return a.Provision.Directory == b.Provision.Directory &&
		a.Provision.Volume.Driver == b.Provision.Volume.Driver &&
		maps.Equal(a.Provision.Volume.Options, b.Provision.Volume.Options)
}

func formatVolumeType(volumeType target.VolumeType) string {
	kind, text := parseVolumeType(volumeType)
	switch kind {
	case volumesInFolder:
		return "folders in " + text
	case volumesOnNFS:
		return "folders of " + text
	case volumesOfManifest:
		return "as the manifest says it"
	default:
		return "volumes of Docker"
	}
}
