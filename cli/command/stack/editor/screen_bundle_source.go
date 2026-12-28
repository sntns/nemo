package editor

type bundleSourceScreen struct {
	choiceField
	draft *draft
}

func newBundleSourceScreen(d *draft) *bundleSourceScreen {
	options := []option{
		{value: string(bundlesInRegistry), label: "In a registry", help: "for a private one, run docker login first"},
		{value: string(bundlesInFolder), label: "In a folder", help: "OCI layouts that nemo bundle build or nemo bundle copy wrote"},
		{value: string(bundlesAtRemote), label: "Elsewhere", help: "you write the address"},
	}
	return &bundleSourceScreen{choiceField: newChoiceField(options, string(d.bundleSource)), draft: d}
}

func (s *bundleSourceScreen) Title() string { return "Where are the bundles?" }

func (s *bundleSourceScreen) Description() string { return "" }

func (s *bundleSourceScreen) Save() error {
	s.draft.bundleSource = bundleSource(s.selectedValue())
	return nil
}
