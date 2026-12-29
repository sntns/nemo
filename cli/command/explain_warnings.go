package command

import (
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/target"
)

// ExplainWarning returns what to do about a warning on a stack, or "" if there is nothing to
// say. The command that it gives selects the stack with the same flags.
func ExplainWarning(remedy errdefs.Remedy, stackOptions StackOptions) string {
	if remedy.Code != errdefs.RemedyUninstallFromTarget {
		return formatRemedy(remedy)
	}
	downCommand := "nemo down" + stackOptions.FormatFlags()
	targetArgument := " --target " + quoteForShell(FormatTarget(target.ParseIdentity(remedy.Target)))
	if remedy.Host != "" {
		return "To remove it from there: " + downCommand + " --host " + quoteForShell(remedy.Host) + targetArgument
	}
	if remedy.Context != "" {
		return "To remove it from there: " + downCommand + " --context " + quoteForShell(remedy.Context) + targetArgument
	}
	return "To remove it from there, give this target in the manifest again, then run " + downCommand + "\n" +
		"  If this target no longer exists, remove its records: nemo stack rm " + remedy.Stack + targetArgument + " --force"
}

// NewWarningExplainer returns a sink that adds what to do to the text of each warning.
func NewWarningExplainer(sink event.Sink, stackOptions StackOptions) event.Sink {
	return event.SinkFunc(func(e event.Event) {
		if e.Kind == event.Warning && e.Remedy != nil {
			explanation := ExplainWarning(*e.Remedy, stackOptions)
			if explanation != "" {
				e.Text += "\n  " + explanation
			}
		}
		sink.Emit(e)
	})
}
