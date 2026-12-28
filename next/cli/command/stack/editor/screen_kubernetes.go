package editor

import (
	"encoding/json"
	"fmt"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// The keys of the block target.kubernetes that the editor asks for.
const (
	kubeconfigKey  = "kubeconfig"
	kubeContextKey = "context"
)

type kubeconfigScreen struct {
	sourceField
	draft *draft
	// isGiven is true if the manifest had a kubeconfig.
	isGiven bool
}

func newKubeconfigScreen(d *draft) *kubeconfigScreen {
	var source manifest.Source
	_ = d.readKubernetesSetting(kubeconfigKey, &source) //nolint:errcheck // the review shows it
	sourceKinds := append(secretSourceKinds(source.Key), sourceKind{key: noneKey})
	return &kubeconfigScreen{
		sourceField: newSourceField("Source", sourceKinds, source.Key, source.Value),
		draft:       d,
		isGiven:     source.Key != "",
	}
}

func (s *kubeconfigScreen) Title() string { return "Which kubeconfig reaches the cluster?" }

func (s *kubeconfigScreen) Description() string {
	return "Choose none for the one that kubectl uses."
}

func (s *kubeconfigScreen) Save() error {
	if !s.isChanged() {
		return nil
	}
	if err := s.checkText(s.isGiven); err != nil {
		return err
	}
	if s.kind().key == noneKey || s.text() == "" {
		return s.draft.writeKubernetesSetting(kubeconfigKey, nil)
	}
	return s.draft.writeKubernetesSetting(kubeconfigKey, newTypedSource(s.kind().key, s.text()))
}

type kubeContextScreen struct {
	textField
	draft *draft
}

func newKubeContextScreen(d *draft) *kubeContextScreen {
	kubeContext := ""
	_ = d.readKubernetesSetting(kubeContextKey, &kubeContext) //nolint:errcheck // the review shows it
	return &kubeContextScreen{textField: newTextField(kubeContext, "production"), draft: d}
}

func (s *kubeContextScreen) Title() string { return "Which context of the kubeconfig?" }

func (s *kubeContextScreen) Description() string { return "Leave it empty for the current one." }

func (s *kubeContextScreen) Save() error {
	if !s.isChanged() {
		return nil
	}
	if s.text() == "" {
		return s.draft.writeKubernetesSetting(kubeContextKey, nil)
	}
	return s.draft.writeKubernetesSetting(kubeContextKey, s.text())
}

func (d *draft) readKubernetesSettings() (map[string]json.RawMessage, error) {
	settingsJSON := d.manifest.Target.Settings[kubernetesName]
	if len(settingsJSON) == 0 || string(settingsJSON) == "null" {
		return map[string]json.RawMessage{}, nil
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(settingsJSON, &settings); err != nil {
		return nil, fmt.Errorf("target.%s: %w", kubernetesName, err)
	}
	return settings, nil
}

// readKubernetesSetting decodes a setting. It leaves value as it is if there is none.
func (d *draft) readKubernetesSetting(key string, value any) error {
	settings, err := d.readKubernetesSettings()
	if err != nil || len(settings[key]) == 0 {
		return err
	}
	if err := json.Unmarshal(settings[key], value); err != nil {
		return fmt.Errorf("target.%s.%s: %w", kubernetesName, key, err)
	}
	return nil
}

// writeKubernetesSetting changes one setting and keeps the others. nil removes it.
func (d *draft) writeKubernetesSetting(key string, value any) error {
	settings, err := d.readKubernetesSettings()
	if err != nil {
		return err
	}
	delete(settings, key)
	if value != nil {
		valueJSON, err := json.Marshal(value)
		if err != nil {
			return err
		}
		settings[key] = valueJSON
	}
	if len(settings) == 0 {
		d.manifest.Target.Settings = nil
		return nil
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	d.manifest.Target.Settings = map[string]json.RawMessage{kubernetesName: settingsJSON}
	return nil
}
