package editor

import (
	"slices"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

// The size of the terminal until it gives its own.
const (
	defaultWidth  = 80
	defaultHeight = 24
)

// model is the editor on its terminal: the question that it shows, and how the person got
// there.
type model struct {
	draft    *draft
	question question
	screen   screen
	// cameFromReview is true if the person opened the question from its line in the review.
	cameFromReview bool
	visitedSteps   map[step]bool
	// hasSeenReview is true once the person has seen the whole stack.
	hasSeenReview bool
	// problem is why the last answer was refused.
	problem string
	// isAskingToQuit is true after esc, until the person confirms.
	isAskingToQuit bool
	isSaved        bool

	spinner spinner.Model
	// isSpinning is true while something is being read.
	isSpinning bool

	width  int
	height int
}

func newModel(d *draft) *model {
	newModel := &model{
		draft:        d,
		visitedSteps: map[step]bool{},
		spinner:      spinner.New(spinner.WithSpinner(spinner.Dot)),
		width:        defaultWidth,
		height:       defaultHeight,
	}
	firstQuestion := question{kind: questionReview}
	if d.mode == ModeCreate {
		firstQuestion = d.listQuestions()[0]
	}
	newModel.openQuestion(firstQuestion)
	return newModel
}

func (m *model) openQuestion(q question) {
	m.draft.forgetLists()
	m.question = q
	m.screen = newScreen(m.draft, q)
	m.visitedSteps[q.step()] = true
	m.problem = ""
	if q.kind == questionReview {
		m.cameFromReview = false
		m.hasSeenReview = true
	}
}

// Init starts to read the bundles of the manifest.
func (m *model) Init() tea.Cmd {
	return m.startReading()
}

// startReading reads what the question needs, and shows the spinner meanwhile.
func (m *model) startReading() tea.Cmd {
	readCommand := m.draft.startReading(m.question)
	m.draft.forgetLists()
	if m.isSpinning || !m.draft.reader.isReading() {
		return readCommand
	}
	m.isSpinning = true
	return tea.Batch(readCommand, m.spinner.Tick)
}

// Update handles a message of the terminal, or what the reader read.
func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		m.width = message.Width
		m.height = message.Height
	case spinner.TickMsg:
		if !m.draft.reader.isReading() {
			m.isSpinning = false
			return m, nil
		}
		var nextTick tea.Cmd
		m.spinner, nextTick = m.spinner.Update(message)
		return m, nextTick
	case bundleRead, versionsRead, folderRead:
		m.draft.reader.keep(message)
		m.draft.forgetLists()
	case tea.PasteMsg:
		m.problem = ""
		if err := m.screen.HandlePaste(message.Content); err != nil {
			m.problem = err.Error()
		}
	case tea.MouseWheelMsg:
		m.handleWheel(message)
	case tea.KeyPressMsg:
		return m, m.handleKey(message)
	}
	return m, nil
}

// handleWheel moves the cursor as the arrows do.
func (m *model) handleWheel(wheel tea.MouseWheelMsg) {
	if m.isAskingToQuit {
		return
	}
	switch wheel.Button {
	case tea.MouseWheelUp:
		m.screen.HandleKey(tea.KeyPressMsg{Code: tea.KeyUp})
	case tea.MouseWheelDown:
		m.screen.HandleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	}
}

func (m *model) handleKey(key tea.KeyPressMsg) tea.Cmd {
	if key.String() == "ctrl+c" {
		return tea.Quit
	}
	if m.isAskingToQuit {
		m.isAskingToQuit = false
		if key.String() == "y" {
			return tea.Quit
		}
		return nil
	}

	switch key.String() {
	case "esc":
		m.isAskingToQuit = true
		return nil
	case "shift+tab":
		m.goBack()
		return m.startReading()
	case "ctrl+r":
		m.openQuestion(question{kind: questionReview})
		return m.startReading()
	}

	m.problem = ""
	if !m.screen.HandleKey(key) {
		return nil
	}
	if review, isReview := m.screen.(*reviewScreen); isReview {
		return m.handleReviewLine(review.selectedLine)
	}
	return m.saveAnswer()
}

// saveAnswer writes the answer in the manifest and opens the next question.
func (m *model) saveAnswer() tea.Cmd {
	err := m.screen.Save()
	m.draft.forgetLists()
	if err != nil {
		m.problem = err.Error()
		return nil
	}
	if m.question.step() == stepBundles {
		m.draft.reader.forgetErrors()
	}
	m.goForward()
	return m.startReading()
}

// handleReviewLine opens the question of a line, or saves the stack.
func (m *model) handleReviewLine(line reviewLine) tea.Cmd {
	if line.isSave {
		if m.draft.isDockerMissing() {
			m.problem = "first say which Docker, on its line"
			return nil
		}
		if err := m.draft.manifest.Validate(); err != nil {
			m.problem = err.Error()
			return nil
		}
		m.isSaved = true
		return tea.Quit
	}
	if line.question == nil {
		return nil
	}
	m.openQuestion(*line.question)
	m.cameFromReview = true
	return m.startReading()
}

// goForward opens the next question. A person who came from the review goes back to it at
// the end of the step, because the answer on the bundles or on the target changes the
// questions that follow. A parameter or a credential changes no other question.
func (m *model) goForward() {
	review := question{kind: questionReview}
	questions := m.draft.listQuestions()
	index := slices.Index(questions, m.question)
	if index < 0 || index+1 >= len(questions) {
		m.openQuestion(review)
		return
	}
	nextQuestion := questions[index+1]
	if m.cameFromReview {
		isLastOfStep := nextQuestion.step() != m.question.step()
		isInput := m.question.step() == stepParameters || m.question.step() == stepCredentials
		if isLastOfStep || isInput {
			m.openQuestion(review)
			return
		}
	}
	m.openQuestion(nextQuestion)
}

// goBack opens the former question, without the answer to the current one.
func (m *model) goBack() {
	if m.cameFromReview {
		m.openQuestion(question{kind: questionReview})
		return
	}
	questions := m.draft.listQuestions()
	index := slices.Index(questions, m.question)
	if index > 0 {
		m.openQuestion(questions[index-1])
	}
}
