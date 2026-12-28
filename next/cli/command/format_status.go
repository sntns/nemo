package command

import (
	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// FormatRunStatus colors how a run ended: a success is what one expects, and has no color.
func FormatRunStatus(runStatus records.RunStatus) string {
	switch runStatus {
	case records.Failed:
		return formatter.Red.Render(string(runStatus))
	case records.Canceled:
		return formatter.Yellow.Render(string(runStatus))
	case records.Running:
		return formatter.Cyan.Render(string(runStatus))
	default:
		return string(runStatus)
	}
}

// FormatState colors the state of an installation or of a part of it.
func FormatState(state status.State) string {
	switch state {
	case status.Ready:
		return formatter.Green.Render(string(state))
	case status.Failed:
		return formatter.Red.Render(string(state))
	case status.Pending, engine.StateNotReady:
		return formatter.Yellow.Render(string(state))
	case "":
		return EmptyCell
	default:
		return string(state)
	}
}
