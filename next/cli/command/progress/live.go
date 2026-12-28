package progress

import (
	"io"
	"sync"
	"time"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/event"
)

// The size of a terminal that does not give it.
const (
	defaultWidth  = 80
	defaultHeight = 24
)

// LivePrinter shows a command on a terminal: a line for each node of its plan, which changes
// in place. live_model.go has what happened, live_layout.go the lines, and live_screen.go
// writes them over the former ones.
type LivePrinter struct {
	// text prints the events outside of a command, such as the wait for a lock.
	text *TextPrinter
	// showAllServices is for --all.
	showAllServices bool
	getSize         func() (width, height int)
	now             func() time.Time

	mu     sync.Mutex
	screen liveScreen
	// command is nil if no command runs.
	command     *liveCommand
	stopRefresh chan struct{}
}

// NewLivePrinter returns a printer for a terminal. out keeps the styles. With showAllServices,
// the services of all the installations at work have a line.
func NewLivePrinter(terminal, out io.Writer, showAllServices bool) *LivePrinter {
	return &LivePrinter{
		text:            NewTextPrinter(out),
		showAllServices: showAllServices,
		getSize: func() (int, int) {
			width, height := formatter.GetTerminalSize(terminal)
			if width == 0 || height == 0 {
				return defaultWidth, defaultHeight
			}
			return width, height
		},
		now:    time.Now,
		screen: liveScreen{out: out},
	}
}

// Emit shows an event.
func (p *LivePrinter) Emit(e event.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.command == nil && isCommandStep(e) && !e.Status.IsEnded() {
		p.command = newLiveCommand(e, p.now())
		p.command.showAllServices = p.showAllServices
		p.stopRefresh = make(chan struct{})
		go p.refresh(p.stopRefresh)
	}
	if p.command == nil {
		p.text.Emit(e)
		return
	}
	p.command.apply(e, p.now())
	if e.Action == event.ActionConnect && !e.Status.IsEnded() {
		p.paintFrame() // the last one until the target answers: see refresh
	}
	if !p.command.endedAt.IsZero() {
		close(p.stopRefresh)
		width, height := p.getSize()
		p.screen.paint(p.command.formatResult(width), width, height)
		p.screen.release()
		p.command = nil
	}
}

// refresh paints a frame at each interval, for the spinners and the durations, until the
// command ends. It paints none during a connection: it would erase the question of ssh.
func (p *LivePrinter) refresh(stop chan struct{}) {
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			p.mu.Lock()
			hasEnded := p.stopRefresh != stop || p.command == nil // while this frame waited
			if !hasEnded && !p.command.isConnecting() {
				p.paintFrame()
			}
			p.mu.Unlock()
		}
	}
}

// paintFrame needs the lock.
func (p *LivePrinter) paintFrame() {
	width, height := p.getSize()
	p.screen.paint(p.command.formatFrame(width, height, p.now()), width, height)
}
