package progress

import (
	"cmp"
	"strings"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// actionVerb holds the present and past forms of an action.
type actionVerb struct {
	present string
	past    string
}

// actionVerbs holds the verbs of the actions that nemo knows. The action of a
// plugin is printed as it is.
var actionVerbs = map[event.Action]actionVerb{
	event.Action(plan.ActionInstall):   {"installing", "installed"},
	event.Action(plan.ActionUpgrade):   {"upgrading", "upgraded"},
	event.Action(plan.ActionUninstall): {"uninstalling", "uninstalled"},
	event.Action(plan.ActionCreate):    {"creating", "created"},
	event.Action(plan.ActionRecreate):  {"recreating", "recreated"},
	event.Action(plan.ActionRemove):    {"removing", "removed"},
	event.Action(plan.ActionLoad):      {"loading", "loaded"},
	event.ActionConnect:                {"connecting to", "connected to"},
	event.ActionObserve:                {"inspecting", "inspected"},
	event.ActionPull:                   {"pulling", "pulled"},
	event.ActionPush:                   {"pushing", "pushed"},
	event.ActionCopy:                   {"copying", "copied"},
	event.ActionRead:                   {"reading", "read"},
	event.ActionStart:                  {"starting", "started"},
	event.ActionStop:                   {"stopping", "stopped"},
	event.ActionWait:                   {"waiting", "waited"},
	event.ActionMove:                   {"moving", "moved"},
}

// formatSubject returns the start of a line: the node of the event, or its
// stack. A command on a bundle has neither.
func formatSubject(e event.Event) string {
	if e.NodeID == "" && e.Stack == "" {
		return ""
	}
	if e.NodeID == "" {
		return e.Stack + ": "
	}
	kind, name, _ := strings.Cut(e.NodeID, ":")
	if kind == string(plan.KindInstallation) || kind == string(event.ActionStatus) {
		return name + ": "
	}
	return kind + " " + name + ": "
}

// formatRunningStep returns a step such as "pulling image nginx:1 (15s): 3 MB".
func formatRunningStep(e event.Event, duration time.Duration) string {
	action := string(e.Action)
	if verb, ok := actionVerbs[e.Action]; ok {
		action = verb.present
	}
	line := strings.TrimSpace(action+" "+formatResource(e)) + formatDuration(duration)
	if e.Text != "" {
		line += ": " + e.Text
	}
	return line
}

// formatEndedStep returns a step such as "pulled image nginx:1 (15s)".
func formatEndedStep(e event.Event, started bool, duration time.Duration) string {
	if e.Status == event.Canceled && !started {
		return "not started"
	}

	outcome := string(e.Status)
	switch e.Status {
	case event.Done:
		if verb, ok := actionVerbs[e.Action]; ok {
			outcome = verb.past
		} else if e.Action != "" {
			outcome = string(e.Action) + " done"
		}
	case event.Failed, event.Canceled:
		outcome = strings.TrimSpace(string(e.Action) + " " + string(e.Status))
	}

	detail := cmp.Or(e.Reason, e.Text)
	if detail != "" {
		detail = ": " + detail
	}
	if e.Action == "" {
		return strings.TrimSpace(formatResource(e)+" "+outcome) + detail + formatDuration(duration)
	}
	return strings.TrimSpace(outcome+" "+formatResource(e)) + formatDuration(duration) + detail
}

func formatResource(e event.Event) string {
	if e.Action == event.ActionWait {
		return ""
	}
	return strings.Replace(e.Resource, ":", " ", 1)
}

func formatDuration(duration time.Duration) string {
	if duration < time.Second {
		return ""
	}
	return " (" + duration.String() + ")"
}
