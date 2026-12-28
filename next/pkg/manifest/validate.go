package manifest

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

var (
	// stackNamePattern is the pattern of a project name in compose. The name is
	// also used as the folder of the records, or as a key in a bucket.
	stackNamePattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	installationNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
)

// ValidateStackName checks the name of a stack.
func ValidateStackName(name string) error {
	if name == "" {
		return errdefs.Errorf(errdefs.ErrInvalid, "the name of the stack is required")
	}
	if !stackNamePattern.MatchString(name) {
		return errdefs.Errorf(errdefs.ErrInvalid, "invalid stack name %s: use lowercase letters, digits, - and _, starting with a letter or a digit", name)
	}
	return nil
}

// ValidateInstallationName checks the name of an installation.
func ValidateInstallationName(name string) error {
	if !installationNamePattern.MatchString(name) {
		return errdefs.Errorf(errdefs.ErrInvalid, "invalid installation name %q: use lowercase letters, digits, ., - and _, starting with a letter or a digit", name)
	}
	return nil
}

// Validate checks the manifest and returns all the mistakes together, each with
// its place. It does not change the manifest, because several commands may use
// it at the same time.
func (m *Manifest) Validate() error {
	var diagnostics errdefs.Diagnostics
	if err := ValidateStackName(m.Name); err != nil {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("", errdefs.ErrInvalid, "%v", err))
	}
	diagnostics = append(diagnostics, m.validateTarget()...)
	if m.History < 0 {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("history", errdefs.ErrInvalid, "expected a number of runs, 0 or more"))
	}
	diagnostics = append(diagnostics, m.validateRecords()...)
	diagnostics = append(diagnostics, m.validateRemote()...)
	diagnostics = append(diagnostics, m.validateInstaller()...)
	diagnostics = append(diagnostics, m.validateSources()...)
	diagnostics = append(diagnostics, validateCredentials("credentials", m.Credentials)...)
	diagnostics = append(diagnostics, m.validateNetworks()...)
	diagnostics = append(diagnostics, m.validateVolumes()...)
	diagnostics = append(diagnostics, m.validateInstallations()...)
	return diagnostics.Err()
}

func (m *Manifest) validateTarget() errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	if m.Target.Host != "" && m.Target.Context != "" {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target", errdefs.ErrInvalid, "host and context cannot be used together"))
	}
	if m.Target.TLS != nil && *m.Target.TLS == (TLS{}) {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.tls", errdefs.ErrInvalid, emptyTLSMessage))
	}
	if m.Target.Images != "" && m.Target.Images != target.ImagesRegistry && m.Target.Images != target.ImagesLoad {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.images", errdefs.ErrInvalid, "expected registry or load"))
	}

	for _, name := range slices.Sorted(maps.Keys(m.Target.Volumes)) {
		volumeType := m.Target.Volumes[name]
		if err := volumeType.Validate(); err != nil {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.volumes."+name, errdefs.ErrInvalid, "%v", err))
		}
	}

	// The only allowed block has the name of the orchestrator of the target.
	for _, name := range slices.Sorted(maps.Keys(m.Target.Settings)) {
		if name == m.Target.Orchestrator {
			continue
		}
		if name == configurationKey {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target."+name, errdefs.ErrInvalid, "unknown key: move the keys of this block under target"))
			continue
		}
		suggestion := didyoumean.FormatSuggestion(name, targetKeys)
		if suggestion != "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target."+name, errdefs.ErrInvalid, "unknown key. %s", suggestion))
			continue
		}
		if m.Target.Orchestrator == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target."+name, errdefs.ErrInvalid, "unknown key: if these are the settings of an orchestrator, also set target.orchestrator"))
			continue
		}
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target."+name, errdefs.ErrInvalid, "unknown key: only the settings of the orchestrator of the target, %s, are accepted", m.Target.Orchestrator))
	}
	return diagnostics
}

// validateRecords checks the location of the records. A relative folder must
// start with . or .., as for a bind mount of compose. A single word is refused,
// because the user may have meant something else.
func (m *Manifest) validateRecords() errdefs.Diagnostics {
	if m.Records == "" {
		return nil
	}
	scheme, _, isURL := strings.Cut(m.Records, "://")
	if isURL && scheme == "" {
		return errdefs.NewInvalidFieldError("records", "%q is not a folder or a URL", m.Records)
	}
	if isURL || IsAbsolutePath(m.Records) {
		return nil
	}
	// These two were the locations of nemo 0.21.
	if m.Records == "home" {
		return errdefs.NewInvalidFieldError("records", "remove this line: without it, the records are in the home of nemo, ~/.nemo by default")
	}
	if m.Records == "target" {
		return errdefs.NewInvalidFieldError("records", "the location target no longer exists: give a folder, such as ./records, or a shared location, such as s3://BUCKET/PREFIX")
	}
	firstFolder, _, _ := strings.Cut(filepath.ToSlash(m.Records), "/")
	if firstFolder != "." && firstFolder != ".." {
		return errdefs.NewInvalidFieldError("records", "%s is not a valid location: for a folder, write ./%s", m.Records, m.Records)
	}
	return nil
}

// validateRemote checks the template with the name and the version of a bundle
// that does not exist.
func (m *Manifest) validateRemote() errdefs.Diagnostics {
	if m.Remote == "" {
		return nil
	}
	if _, err := m.formatRemote("component", "1.0.0"); err != nil {
		return errdefs.NewInvalidFieldError("remote", "%v", err)
	}
	return nil
}

func (m *Manifest) validateInstaller() errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	if m.Installer.Deadline < 0 {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("installer.deadline", errdefs.ErrInvalid, "%s is not valid: %s", m.Installer.Deadline, invalidDeadlineMessage))
	}
	for _, name := range slices.Sorted(maps.Keys(m.Installer.Settings)) {
		if len(m.Installer.Settings[name]) == 0 {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("installer."+name, errdefs.ErrInvalid, "the settings are empty"))
		}
		if name == m.Installer.DriverName() {
			continue
		}
		suggestion := didyoumean.FormatSuggestion(name, installerKeys)
		if suggestion != "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("installer."+name, errdefs.ErrInvalid, "unknown key. %s", suggestion))
			continue
		}
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("installer."+name, errdefs.ErrInvalid, "these settings are not used, because the driver of the installer is %s", m.Installer.DriverName()))
	}
	return diagnostics
}

// validateSources checks that each source of the manifest has a key.
func (m *Manifest) validateSources() errdefs.Diagnostics {
	const message = "expected a source: env, path, command or value"
	var diagnostics errdefs.Diagnostics

	if m.Target.TLS != nil {
		if m.Target.TLS.CA != nil && m.Target.TLS.CA.Key == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.tls.ca", errdefs.ErrInvalid, message))
		}
		if m.Target.TLS.Cert != nil && m.Target.TLS.Cert.Key == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.tls.cert", errdefs.ErrInvalid, message))
		}
		if m.Target.TLS.Key != nil && m.Target.TLS.Key.Key == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("target.tls.key", errdefs.ErrInvalid, message))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(m.Parameters)) {
		parameter := m.Parameters[name]
		if parameter.Source != nil && parameter.Source.Key == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("parameters."+name, errdefs.ErrInvalid, message))
		}
	}
	for _, credential := range m.Credentials {
		if credential.Source.Key == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("credentials."+credential.Name, errdefs.ErrInvalid, message))
		}
	}

	for _, installation := range m.Installations {
		for _, name := range slices.Sorted(maps.Keys(installation.Parameters)) {
			parameter := installation.Parameters[name]
			if parameter.Source != nil && parameter.Source.Key == "" {
				diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(installation.Name+": parameters."+name, errdefs.ErrInvalid, message))
			}
		}
		for _, credential := range installation.Credentials {
			if credential.Source.Key == "" {
				diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(installation.Name+": credentials."+credential.Name, errdefs.ErrInvalid, message))
			}
		}
		if installation.External != nil {
			for _, name := range slices.Sorted(maps.Keys(installation.External.Outputs)) {
				if installation.External.Outputs[name].Key == "" {
					diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(installation.Name+": external.outputs."+name, errdefs.ErrInvalid, message))
				}
			}
		}
	}
	return diagnostics
}

// validateNetworks checks that nothing is asked of an external network: nemo does not
// create it.
func (m *Manifest) validateNetworks() errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	for _, key := range slices.Sorted(maps.Keys(m.Networks)) {
		network := m.Networks[key]
		if network.External != nil && *network.External && network.HasSettings() {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("networks."+key, errdefs.ErrInvalid, "nemo does not create an external network, so only name is accepted with external"))
		}
	}
	return diagnostics
}

// validateVolumes checks that nothing is asked of an external volume: nemo does not
// create it.
func (m *Manifest) validateVolumes() errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	for _, key := range slices.Sorted(maps.Keys(m.Volumes)) {
		volume := m.Volumes[key]
		if volume.External != nil && *volume.External && volume.HasSettings() {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("volumes."+key, errdefs.ErrInvalid, "nemo does not create an external volume, so only name is accepted with external"))
		}
	}
	return diagnostics
}

func (m *Manifest) validateInstallations() errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	installationNames := map[string]bool{}
	installationsWithoutAddress := []string{}

	for index, installation := range m.Installations {
		place := installation.Name
		if installation.Name == "" {
			place = fmt.Sprintf("installations[%d]", index)
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "name is required"))
		} else if !installationNamePattern.MatchString(installation.Name) {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "invalid name: use lowercase letters, digits, ., - and _, starting with a letter or a digit"))
		} else if installationNames[installation.Name] {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "this installation is listed twice"))
		}
		installationNames[installation.Name] = true

		if installation.External != nil {
			if installation.Bundle != (BundleRef{}) ||
				len(installation.Parameters) > 0 ||
				len(installation.Credentials) > 0 ||
				len(installation.Sensitive) > 0 ||
				len(installation.Dependencies) > 0 ||
				installation.Override != "" {
				diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "external: nemo does not run an external installation, so only external.repository and external.outputs are accepted"))
			}
			if installation.External.Repository != "" {
				if _, err := ParseAddress(installation.External.Repository); err != nil {
					diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "external.repository: %v", err))
				}
			}
			continue
		}

		bundle := installation.Bundle
		if bundle.File != "" && bundle.Repository != "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "bundle: file and repository cannot be used together"))
		} else if bundle.File != "" && bundle.Version != "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "bundle: file and version cannot be used together, because the file has its own version"))
		} else if bundle.File == "" && bundle.Version == "" {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "bundle: version is required"))
		}
		diagnostics = append(diagnostics, validateCredentials(place+": credentials", installation.Credentials)...)
		for _, parameterName := range installation.Sensitive {
			if parameterName == "" {
				diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "sensitive: the name of a parameter is empty"))
			}
		}

		if m.Remote == "" && bundle.File == "" && bundle.Repository == "" {
			installationsWithoutAddress = append(installationsWithoutAddress, installation.Name)
			continue
		}
		if bundle.File == "" && bundle.Version == "" {
			continue
		}
		bundleAddress, err := m.BundleAddress(installation)
		if err != nil {
			// The mistake is in remote. validateRemote reports it, once.
			continue
		}
		if _, err := ParseAddress(bundleAddress); err != nil {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "bundle: %v", err))
		}
	}

	if len(installationsWithoutAddress) > 0 {
		diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic("remote", errdefs.ErrInvalid, "required to find the bundles of %s: set docker://REGISTRY/{{ .Component }}:{{ .Version }} or oci:DIRECTORY/{{ .Component }}.oci", strings.Join(installationsWithoutAddress, ", ")))
	}

	for _, installation := range m.Installations {
		for _, alias := range slices.Sorted(maps.Keys(installation.Dependencies)) {
			dependencyName := installation.Dependencies[alias]
			if !installationNames[dependencyName] {
				diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "dependency %s is bound to %s, which is not an installation of the stack", alias, dependencyName))
			}
		}
	}
	return diagnostics
}

func validateCredentials(place string, credentials []Credential) errdefs.Diagnostics {
	var diagnostics errdefs.Diagnostics
	credentialNames := map[string]bool{}
	for index, credential := range credentials {
		if credential.Name == "" {
			credentialPlace := fmt.Sprintf("%s[%d]", place, index)
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(credentialPlace, errdefs.ErrInvalid, "name is required"))
		} else if credentialNames[credential.Name] {
			diagnostics = append(diagnostics, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "credential %s is given twice", credential.Name))
		}
		credentialNames[credential.Name] = true
	}
	return diagnostics
}
