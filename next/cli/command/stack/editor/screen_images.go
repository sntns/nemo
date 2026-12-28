package editor

import "github.com/sntns/nemo/next/pkg/target"

type imagesScreen struct {
	choiceField
	draft *draft
}

func newImagesScreen(d *draft) *imagesScreen {
	options := []option{
		{value: target.ImagesRegistry, label: "The target pulls them", help: "from their registry"},
		{value: target.ImagesLoad, label: "nemo loads them", help: "for a target of one machine, without a registry"},
	}
	return &imagesScreen{choiceField: newChoiceField(options, d.getImages()), draft: d}
}

// getImages returns how the images reach the target. The images of a folder are not in a
// registry, so nemo suggests to load them to the person who chooses a folder.
func (d *draft) getImages() string {
	if d.manifest.Target.Images != "" {
		return d.manifest.Target.Images
	}
	if d.bundleSource == bundlesInFolder && !d.hasFolderRemote {
		return target.ImagesLoad
	}
	return target.ImagesRegistry
}

func (s *imagesScreen) Title() string { return "How do the images reach the target?" }

func (s *imagesScreen) Description() string { return "" }

func (s *imagesScreen) Save() error {
	images := s.selectedValue()
	if s.draft.manifest.Target.Images == "" && images == target.ImagesRegistry && s.draft.getImages() == images {
		return nil // it is the default
	}
	s.draft.manifest.Target.Images = images
	return nil
}
