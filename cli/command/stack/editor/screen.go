package editor

import tea "charm.land/bubbletea/v2"

// screen asks one question. It reads the manifest when it is opened, and writes it only in
// Save.
type screen interface {
	Title() string
	// Description tells more. It may be empty.
	Description() string
	// Keys tells the keys of the screen, such as "↑/↓ choose".
	Keys() string
	// HandleKey handles a key, but for those of the model. It returns true if the person
	// has answered.
	HandleKey(key tea.KeyPressMsg) (isAnswered bool)
	// HandlePaste handles a text that the person pasted.
	HandlePaste(text string) error
	// View returns the lines of the screen, for a terminal of this width, and the index of
	// the line to keep visible.
	View(width int) (lines []string, cursorLine int)
	// Save checks the answer and writes it in the manifest. An answer that the person did
	// not change changes nothing.
	Save() error
}

func newScreen(d *draft, q question) screen {
	switch q.kind {
	case questionName:
		return newNameScreen(d)
	case questionBundleSource:
		return newBundleSourceScreen(d)
	case questionRegistry:
		return newRegistryScreen(d)
	case questionFolder:
		return newFolderScreen(d)
	case questionRemote:
		return newRemoteScreen(d)
	case questionBundleNames:
		return newBundleNamesScreen(d)
	case questionLayouts:
		return newLayoutsScreen(d)
	case questionVersion:
		return newVersionScreen(d, q.name)
	case questionOrchestrator:
		return newOrchestratorScreen(d)
	case questionKubeconfig:
		return newKubeconfigScreen(d)
	case questionKubeContext:
		return newKubeContextScreen(d)
	case questionDocker:
		return newDockerScreen(d)
	case questionHost:
		return newHostScreen(d)
	case questionContext:
		return newContextScreen(d)
	case questionImages:
		return newImagesScreen(d)
	case questionVolumeType:
		return newVolumeTypeScreen(d, q.name)
	case questionParameter:
		return newParameterScreen(d, q.name, q.installation)
	case questionCredential:
		return newCredentialScreen(d, q.name, q.installation)
	default:
		return newReviewScreen(d)
	}
}
