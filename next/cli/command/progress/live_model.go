package progress

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// restartDelay is how long a service restarts before the screen shows it. A service often
// restarts a few times until the one that it needs is ready.
const restartDelay = 15 * time.Second

// imagesRowID is the ID of the row of all the images that nemo loads or removes.
const imagesRowID = "images"

// liveCommand is what the screen knows of a command that runs. It only changes in apply, and
// it never reads the clock: the caller gives the time.
type liveCommand struct {
	stack     string
	operation string
	// showAllServices shows the services of all the installations at work.
	showAllServices bool
	startedAt       time.Time
	endedAt         time.Time
	// rows are the nodes of the plan, in its order.
	rows []*liveRow
	// steps are the running steps that are not in a node of the plan: the command reads the
	// bundles, it connects to the target.
	steps    []event.Event
	messages []liveMessage
	logs     event.LogTail
	// imageNames has the names to show in place of the digests of the images.
	imageNames plan.ImageNameFormatter
}

// liveRow is a node of the plan: an installation, a network or a volume. All the images to
// load, or to remove, have one row.
type liveRow struct {
	nodeID string
	action event.Action
	// cause is why the plan has this action, such as a new version.
	cause string
	// status is empty until the node starts.
	status    event.Status
	startedAt time.Time
	endedAt   time.Time
	// steps are the running steps inside the node that are not about a service.
	steps []event.Event
	// serviceCount is how many services the installation has, and services are those that
	// its installer has told about.
	serviceCount int
	services     []*liveService
	messages     []liveMessage
	// failures are why the node failed, and logLines are the last lines of its installer.
	failures []string
	logLines []string
	// notRunReason is why the node did not start, such as "web failed".
	notRunReason string
	images       liveImages
}

// liveImages counts the images of the row of the images.
type liveImages struct {
	planned int
	done    int
	// kept are the images that a removal leaves, because something else uses them.
	kept     int
	failed   int
	canceled int
	notRun   int
}

type liveService struct {
	name   string
	status event.Status
	text   string
	// firstRestart is when the service restarted for the first time. It is zero if it did
	// not.
	firstRestart time.Time
}

// liveMessage is a warning, or a note on what the command does.
type liveMessage struct {
	text      string
	isWarning bool
}

func newLiveCommand(e event.Event, now time.Time) *liveCommand {
	return &liveCommand{
		stack:      e.Stack,
		operation:  e.Operation,
		startedAt:  now,
		logs:       event.LogTail{MaxLines: failureLogLines},
		imageNames: plan.ImageNameFormatter{},
	}
}

// apply changes the command as an event says.
func (c *liveCommand) apply(e event.Event, now time.Time) {
	c.logs.Emit(e)
	for _, id := range []string{e.NodeID, e.Resource} {
		if image, isImage := parseImageID(id); isImage {
			c.imageNames.AddImage(image)
		}
	}

	switch e.Kind {
	case event.Plan:
		c.applyPlan(e)
	case event.Warning:
		c.applyWarning(e)
	case event.Step:
		if isCommandStep(e) {
			if e.Status.IsEnded() {
				c.endedAt = now
			}
			return
		}
		row := c.findRow(e.NodeID)
		if row == nil {
			c.applyOwnStep(e)
		} else if row.nodeID == imagesRowID {
			row.applyImage(withImageNames(c.imageNames, e), now)
		} else if e.Resource != "" {
			row.applyResource(e, now)
		} else {
			row.applyStatus(e, c.logs.ListLines(e), now)
		}
	}
}

// applyPlan adds the row of a node, or a note of the plan.
func (c *liveCommand) applyPlan(e event.Event) {
	if e.Action == "" {
		c.addMessage(e.NodeID, liveMessage{text: e.Text})
		return
	}
	row := c.findRow(e.NodeID)
	if row == nil {
		row = &liveRow{nodeID: e.NodeID}
		if _, isImage := parseImageID(e.NodeID); isImage {
			row.nodeID = imagesRowID
		}
		c.rows = append(c.rows, row)
	}
	row.action = e.Action
	if row.nodeID == imagesRowID {
		row.images.planned++
		return
	}
	row.cause = e.Text
	row.serviceCount = int(e.Total)
}

func (c *liveCommand) applyWarning(e event.Event) {
	text := e.Text
	if e.Resource != "" {
		text = formatResource(withImageNames(c.imageNames, e)) + ": " + text
	}
	c.addMessage(e.NodeID, liveMessage{text: text, isWarning: true})
}

// addMessage adds a message under the row of its node, or at the top if the plan does not
// have this node: a network that is kept is not in the plan.
func (c *liveCommand) addMessage(nodeID string, message liveMessage) {
	row := c.findRow(nodeID)
	if row != nil {
		row.messages = append(row.messages, message)
		return
	}
	if nodeID != "" {
		message.text = formatNodeName(nodeID) + ": " + message.text
	}
	c.messages = append(c.messages, message)
}

// applyOwnStep keeps the steps outside of the plan that run. The move of the records leaves a
// message, because the next commands read them at the new place.
func (c *liveCommand) applyOwnStep(e event.Event) {
	c.steps = updateRunningSteps(c.steps, e)
	if e.Action == event.ActionMove && e.Status == event.Done {
		c.messages = append(c.messages, liveMessage{text: formatEndedStep(e, true, 0)})
	}
}

// updateRunningSteps returns the steps that run after an event, the last one to change at the
// end.
func updateRunningSteps(steps []event.Event, e event.Event) []event.Event {
	steps = slices.DeleteFunc(steps, func(step event.Event) bool {
		return step.NodeID == e.NodeID && step.Resource == e.Resource && step.Action == e.Action
	})
	if !e.Status.IsEnded() {
		steps = append(steps, e)
	}
	return steps
}

// findRow returns the row of a node, or nil if the plan does not have it.
func (c *liveCommand) findRow(nodeID string) *liveRow {
	if _, isImage := parseImageID(nodeID); isImage {
		nodeID = imagesRowID
	}
	for _, row := range c.rows {
		if row.nodeID == nodeID {
			return row
		}
	}
	return nil
}

// applyStatus starts or ends the row.
func (r *liveRow) applyStatus(e event.Event, logLines []string, now time.Time) {
	r.action = e.Action
	r.status = e.Status
	if r.startedAt.IsZero() {
		r.startedAt = now
	}
	switch e.Status {
	case event.Working:
		return
	case event.Failed:
		r.failures = append(r.failures, cmp.Or(e.Reason, e.Text))
		r.logLines = logLines
	case event.NotRun:
		r.notRunReason = e.Text
	}
	r.endedAt = now
}

// applyImage counts an image that ends. The row ends with the last image.
func (r *liveRow) applyImage(e event.Event, now time.Time) {
	if e.Resource != "" {
		return
	}
	if r.startedAt.IsZero() {
		r.startedAt = now
	}
	switch e.Status {
	case event.Done:
		r.images.done++
	case event.Unchanged:
		r.images.kept++
	case event.Failed:
		r.images.failed++
		_, name, _ := strings.Cut(e.NodeID, ":")
		r.failures = append(r.failures, name+": "+cmp.Or(e.Reason, e.Text))
	case event.Canceled:
		r.images.canceled++
	case event.NotRun:
		r.images.notRun++
		r.notRunReason = e.Text
	}

	images := r.images
	if images.done+images.kept+images.failed+images.canceled+images.notRun < images.planned {
		r.status = event.Working
		return
	}
	r.endedAt = now
	if images.failed > 0 {
		r.status = event.Failed
	} else if images.canceled > 0 {
		r.status = event.Canceled
	} else if images.notRun > 0 {
		r.status = event.NotRun
	} else {
		r.status = event.Done
	}
}

// applyResource changes the row as a step inside its node says.
func (r *liveRow) applyResource(e event.Event, now time.Time) {
	kind, name, _ := strings.Cut(e.Resource, ":")
	isService := e.Action == "" && (kind == "service" || kind == "job")
	if !isService {
		r.steps = updateRunningSteps(r.steps, e)
		return
	}

	index := slices.IndexFunc(r.services, func(service *liveService) bool {
		return service.name == name
	})
	if index < 0 {
		index = len(r.services)
		r.services = append(r.services, &liveService{name: name})
	}
	service := r.services[index]
	service.status = e.Status
	service.text = e.Text
	// Swarm says "restarting: exit code 1", and Compose "after 2 restarts: exit code 1".
	if service.firstRestart.IsZero() && strings.Contains(e.Text, "restart") {
		service.firstRestart = now
	}
}

func (s *liveService) isReady() bool {
	return s.status == event.Done || s.status == event.Unchanged
}

// needsAttention is true for a service that the user may have to repair: it failed, or it is
// not ready long after it restarted.
func (s *liveService) needsAttention(now time.Time) bool {
	if s.status == event.Failed {
		return true
	}
	return !s.isReady() && !s.firstRestart.IsZero() && now.Sub(s.firstRestart) >= restartDelay
}

func (r *liveRow) countReadyServices() int {
	count := 0
	for _, service := range r.services {
		if service.isReady() {
			count++
		}
	}
	return count
}

// isExplainedByService is true if the line of a service already says why the row failed.
func (r *liveRow) isExplainedByService(failure string) bool {
	for _, service := range r.services {
		if service.status == event.Failed && service.text != "" && strings.Contains(failure, service.text) {
			return true
		}
	}
	return false
}

// formatNodeName returns the name of a node: "api" for an installation, "network
// shop_default" for a network.
func formatNodeName(nodeID string) string {
	kind, name, hasKind := strings.Cut(nodeID, ":")
	if !hasKind {
		return nodeID
	}
	if kind == string(plan.KindInstallation) {
		return formatOnOneLine(name)
	}
	return formatOnOneLine(kind + " " + name)
}

// isCommandStep is true for the start and the end of a command.
func isCommandStep(e event.Event) bool {
	return e.Kind == event.Step && e.NodeID == "" && e.Resource == ""
}
