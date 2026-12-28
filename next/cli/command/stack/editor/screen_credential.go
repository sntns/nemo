package editor

import (
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
)

type credentialScreen struct {
	sourceField
	draft      *draft
	credential declaredInput
	// installationName is empty for the source of the stack.
	installationName string
}

func newCredentialScreen(d *draft, credentialName, installationName string) *credentialScreen {
	credential, _ := findCredential(*d.getCredentials(installationName), credentialName)
	sourceKinds := append(secretSourceKinds(credential.Source.Key), sourceKind{key: noneKey})
	return &credentialScreen{
		sourceField:      newSourceField("Source", sourceKinds, credential.Source.Key, credential.Source.Value),
		draft:            d,
		credential:       d.findCredential(credentialName, installationName),
		installationName: installationName,
	}
}

func (s *credentialScreen) Title() string {
	return formatInputTitle("Credential", s.credential.name, s.installationName)
}

func (s *credentialScreen) Description() string {
	// Its bundle may have been read since the question was opened.
	s.credential = s.draft.findCredential(s.credential.name, s.installationName)
	if len(s.credential.declaredBy) == 0 && s.draft.areBundlesRead() {
		return formatUndeclaredInput(s.installationName)
	}
	notes := []string{}
	if s.credential.description != "" {
		notes = append(notes, strings.TrimSuffix(shortenText(s.credential.description), ".")+".")
	}
	if len(s.credential.declaredBy) > 0 && s.installationName == "" {
		notes = append(notes, "For "+strings.Join(s.credential.declaredBy, ", ")+".")
	}
	if len(s.credential.givenBy) > 0 {
		notes = append(notes, "The manifest gives another value to "+strings.Join(s.credential.givenBy, ", ")+".")
	}
	if len(s.credential.missingFor) > 0 {
		notes = append(notes, "Required.")
	}
	notes = append(notes, "nemo reads it each time that it needs it. Only value writes the secret itself in the manifest.")
	return strings.Join(notes, " ")
}

// Save removes the credential if the person chose none, or emptied its text.
func (s *credentialScreen) Save() error {
	if !s.isChanged() {
		return nil
	}
	credentials := s.draft.getCredentials(s.installationName)
	index := slices.IndexFunc(*credentials, func(credential manifest.Credential) bool { return credential.Name == s.credential.name })
	if err := s.checkText(index >= 0); err != nil {
		return err
	}
	if s.kind().key == noneKey || s.text() == "" {
		if index >= 0 {
			*credentials = slices.Delete(*credentials, index, index+1)
		}
		return nil
	}

	newCredential := manifest.Credential{
		Name:   s.credential.name,
		Source: newTypedSource(s.kind().key, s.text()),
	}
	if index >= 0 {
		(*credentials)[index] = newCredential
		return nil
	}
	*credentials = append(*credentials, newCredential)
	return nil
}
