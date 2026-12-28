package editor

import (
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Masterminds/semver/v3"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// keepVersions is the choice of a person whose bundles have different versions.
const keepVersions = ""

// versionScreen asks for the version of an installation, or of all the bundles at the
// remote if it has no installation. The person chooses it in the list of the registry, or
// types it if there is no list.
type versionScreen struct {
	draft            *draft
	installationName string
	repository       versionRepository
	version          textField
	// list is nil until the versions are read, and if there are none.
	list *choiceField
}

func newVersionScreen(d *draft, installationName string) *versionScreen {
	version := d.findCommonVersion()
	if installationName != "" {
		installation, _ := d.manifest.FindInstallation(installationName)
		version = installation.Bundle.Version
	}
	return &versionScreen{
		draft:            d,
		installationName: installationName,
		repository:       d.findVersionRepository(installationName),
		version:          newTextField(version, "1.4.0"),
	}
}

// versionRepository is the repository whose tags are the versions of a bundle.
type versionRepository struct {
	// address is empty if no registry has the bundle.
	address string
	// tagPrefix and tagSuffix are what the tags have around the version: v for the tag
	// v1.4.0 of the version 1.4.0.
	tagPrefix string
	tagSuffix string
}

// findVersionRepository returns the repository of an installation, or of the first bundle at
// the remote if there is no installation.
func (d *draft) findVersionRepository(installationName string) versionRepository {
	const exampleVersion = "1.4.0"
	if installationName == "" {
		installationNames := d.listRemoteInstallations()
		if len(installationNames) == 0 {
			return versionRepository{}
		}
		installationName = installationNames[0]
	}
	installation, _ := d.manifest.FindInstallation(installationName)
	installation.Bundle.Version = exampleVersion
	address, err := manifest.ParseAddress(d.getBundleAddress(installation))
	if err != nil || address.Reference == nil {
		return versionRepository{}
	}
	tagPrefix, tagSuffix, hasVersion := strings.Cut(address.Tag, exampleVersion)
	if !hasVersion {
		return versionRepository{}
	}
	return versionRepository{
		address:   registryPrefix + address.Repository(),
		tagPrefix: tagPrefix,
		tagSuffix: tagSuffix,
	}
}

// listVersions returns the versions of the tags of a repository, the last one first. nemo up
// refuses a tag that is not the version of its bundle, such as latest or 1.4.
func (r versionRepository) listVersions(tags []string) []string {
	var versions []*semver.Version
	for _, tag := range tags {
		withoutPrefix, hasPrefix := strings.CutPrefix(tag, r.tagPrefix)
		versionText, hasSuffix := strings.CutSuffix(withoutPrefix, r.tagSuffix)
		_, strictErr := semver.StrictNewVersion(strings.TrimPrefix(versionText, "v"))
		version, err := semver.NewVersion(versionText)
		if hasPrefix && hasSuffix && strictErr == nil && err == nil {
			versions = append(versions, version)
		}
	}
	slices.SortFunc(versions, func(a, b *semver.Version) int { return b.Compare(a) })

	var sortedVersions []string
	for _, version := range versions {
		sortedVersions = append(sortedVersions, version.Original())
	}
	return sortedVersions
}

func (s *versionScreen) Title() string {
	if s.installationName != "" {
		return "Which version of " + s.installationName + "?"
	}
	return "Which version of the bundles?"
}

func (s *versionScreen) Description() string {
	if s.installationName == "" {
		description := "For " + strings.Join(s.draft.listRemoteInstallations(), ", ") + "."
		return description + " To change the version of one bundle, open its line in the review."
	}
	installation, _ := s.draft.manifest.FindInstallation(s.installationName)
	if installation.Bundle.Digest != "" {
		return "The manifest requires the digest " + installation.Bundle.Digest + ". Another version removes it."
	}
	return ""
}

func (s *versionScreen) Keys() string {
	s.openList()
	if s.list != nil {
		return s.list.Keys()
	}
	return s.version.Keys()
}

func (s *versionScreen) HandleKey(key tea.KeyPressMsg) bool {
	s.openList()
	if s.list != nil {
		return s.list.HandleKey(key)
	}
	return s.version.HandleKey(key)
}

func (s *versionScreen) HandlePaste(text string) error {
	s.openList()
	if s.list != nil {
		return nil
	}
	return s.version.HandlePaste(text)
}

// openList makes the list once the versions are read.
func (s *versionScreen) openList() {
	if s.list != nil {
		return
	}
	versions := s.repository.listVersions(s.draft.reader.versions[s.repository.address].tags)
	if len(versions) == 0 {
		return
	}
	var options []option
	if s.hasDifferentVersions() {
		options = append(options, option{value: keepVersions, label: "keep the version of each bundle"})
	}
	currentVersion := s.version.initialText
	if currentVersion != "" && !slices.Contains(versions, currentVersion) {
		options = append(options, option{value: currentVersion, label: currentVersion, help: "of the manifest, not in the registry"})
	}
	for _, version := range versions {
		options = append(options, option{value: version, label: version})
	}

	selectedVersion := currentVersion
	if selectedVersion == "" && !s.hasDifferentVersions() {
		selectedVersion = findLastRelease(versions)
	}
	list := newChoiceField(options, selectedVersion)
	s.list = &list
}

func (s *versionScreen) hasDifferentVersions() bool {
	return s.installationName == "" && len(s.draft.listVersions()) > 1
}

// findLastRelease returns the first version that is not a prerelease such as 2.0.0-rc.1, or
// else the first version.
func findLastRelease(versions []string) string {
	for _, version := range versions {
		parsedVersion, err := semver.NewVersion(version)
		if err == nil && parsedVersion.Prerelease() == "" {
			return version
		}
	}
	return versions[0]
}

func (s *versionScreen) View(width int) ([]string, int) {
	versionsRead := s.draft.reader.versions[s.repository.address]
	if versionsRead.isReading {
		return []string{formatReading("the versions of " + strings.TrimPrefix(s.repository.address, registryPrefix))}, 0
	}
	s.openList()
	if s.list != nil {
		return s.list.View(width)
	}
	lines, cursorLine := s.version.View(width)
	if versionsRead.err != nil {
		lines = append(lines, "", " "+formatter.Faint.Render("The versions cannot be listed: "+removeControlCharacters(versionsRead.err.Error())))
	}
	return lines, cursorLine
}

func (s *versionScreen) Save() error {
	if s.draft.reader.versions[s.repository.address].isReading {
		return errors.New("nemo is still reading the versions")
	}
	version := s.version.text()
	if s.list != nil {
		version = s.list.selectedValue()
	}
	if version == keepVersions && s.hasDifferentVersions() {
		return nil
	}
	if version == "" {
		return errors.New("the version is required")
	}
	if s.installationName != "" {
		s.draft.setVersion(s.installationName, version)
		return nil
	}
	for _, installationName := range s.draft.listRemoteInstallations() {
		s.draft.setVersion(installationName, version)
	}
	return nil
}
