package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	sv "github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// Stepper drives an ordered, dynamically-branchable sequence of steps with
// esc-back navigation. The step list is recomputed from State on every move, so
// changing an earlier answer transparently reshapes the downstream steps. A
// FieldReview step shows every earlier answer and can send the user back to
// edit one; after that edit the Stepper walks the steps the change made new or
// whose seed it changed (the choices and starting value a step offers before
// its own answer) before returning to the review, and esc on the edited step
// undoes the edit and returns to the review.
type Stepper struct {
	build func(s *sv.State) []sv.Step
	state *sv.State
	// seeds records, per answered step, the seed it offered when answered.
	seeds map[string]string
}

// NewStepper builds a wizard whose step list is a function of the accumulated
// State. For a static wizard, return a fixed slice ignoring the argument.
func NewStepper(build func(s *sv.State) []sv.Step) *Stepper {
	return &Stepper{build: build, state: sv.NewState(), seeds: map[string]string{}}
}

// outcome is the result of running one screen.
type outcome int

const (
	outcomeNext outcome = iota
	outcomeBack
	outcomeCancel
	// outcomeEdit is returned by the review screen with the key of the step
	// to revisit as the value.
	outcomeEdit
)

// stepRunner renders a screen and reports the entered value plus the
// navigation outcome. It is injected so the navigation/state logic is testable
// without a TTY.
type stepRunner func(sc screen) (value any, oc outcome, err error)

// Run executes the wizard against a real terminal, returning the final State or
// ErrCancelled if the user backed out of the first step or aborted.
func (w *Stepper) Run() (*sv.State, error) {
	return w.run(runScreen)
}

// edit is an edit opened from the review: the step it opened and the answers
// as they were, restored if the user backs out of that step.
type edit struct {
	key   string
	state *sv.State
	seeds map[string]string
}

// run is the pure navigation loop; tests inject a scripted runner.
func (w *Stepper) run(runner stepRunner) (*sv.State, error) {
	index := 0
	var editing *edit
	for {
		steps := w.build(w.state)
		if index >= len(steps) {
			return w.state, nil
		}
		sc := newScreen(steps, w.state, index)
		if sc.field.Kind == sv.FieldReview {
			editing = nil
			w.resetSeeds(steps)
		}
		sc.esc = escAction(index, steps[index].Key, editing)
		value, oc, err := runner(sc)
		if err != nil {
			return nil, err
		}
		switch oc {
		case outcomeCancel:
			return nil, ErrCancelled
		case outcomeBack:
			switch {
			case editing.opened(steps[index].Key):
				w.state, w.seeds = editing.state, editing.seeds
				index = reviewIndex(w.build(w.state))
			case index == 0:
				return nil, ErrCancelled
			default:
				index--
			}
		case outcomeEdit:
			key, _ := value.(string)
			if i, ok := indexOfStep(steps, key); ok {
				index = i
				editing = &edit{key: key, state: w.state.Clone(), seeds: maps.Clone(w.seeds)}
			}
		default: // outcomeNext
			key := steps[index].Key
			w.seeds[key] = seedOf(steps[index], w.state)
			w.state.Set(key, value)
			index++
			if editing != nil {
				index = w.nextToAsk(index)
			}
		}
	}
}

// opened reports whether key is the step this edit opened.
func (e *edit) opened(key string) bool { return e != nil && e.key == key }

// escAction is what esc does on the screen at index: cancel the wizard on its
// first step, undo an edit on the step the review opened, else go back.
func escAction(index int, key string, editing *edit) string {
	switch {
	case editing.opened(key):
		return escToReview
	case index == 0:
		return escCancel
	default:
		return escBack
	}
}

const (
	escBack     = "back"
	escCancel   = "cancel"
	escToReview = "back to review"
)

// resetSeeds re-records the seed of every answered step once all answers are
// in: a step's seed can depend on answers given after it (a later pick
// pre-checks a module asked earlier), so only an edit made from here on may
// change it.
func (w *Stepper) resetSeeds(steps []sv.Step) {
	for _, step := range steps {
		if w.state.Has(step.Key) {
			w.seeds[step.Key] = seedOf(step, w.state)
		}
	}
}

// seedOf fingerprints what a step offers before its own answer: its choices
// and its starting value. An edit that changes it leaves the old answer
// unreliable, so the step is asked again.
func seedOf(step sv.Step, state *sv.State) string {
	f := step.Build(state.Without(step.Key))
	initial := f.Initial
	if set, ok := initial.([]string); ok {
		// A multiselect's starting value is a set: its order means nothing.
		initial = slices.Sorted(slices.Values(set))
	}
	return fmt.Sprintf("%d|%s|%v", f.Kind, choiceValues(f.Choices), initial)
}

// needsAsking reports whether an edit's walk must stop at step: the review,
// a step without an answer, or one whose seed changed since it was answered.
func (w *Stepper) needsAsking(step sv.Step) bool {
	return step.Build(w.state).Kind == sv.FieldReview || !w.state.Has(step.Key) || w.seeds[step.Key] != seedOf(step, w.state)
}

// nextToAsk skips, from index on, the steps an edit left as they were: it
// stops at a step without an answer, one whose seed changed since it was
// answered, or the review.
func (w *Stepper) nextToAsk(index int) int {
	steps := w.build(w.state)
	for ; index < len(steps); index++ {
		if w.needsAsking(steps[index]) {
			return index
		}
	}
	return index
}

func choiceValues(choices []sv.Option) string {
	values := make([]string, len(choices))
	for i, c := range choices {
		values[i] = c.Value
	}
	return strings.Join(values, "\x00")
}

func indexOfStep(steps []sv.Step, key string) (int, bool) {
	for i, step := range steps {
		if step.Key == key {
			return i, true
		}
	}
	return 0, false
}

// reviewIndex is the position of the review step: it always closes a wizard
// that has one, and only such a wizard sends the user to edit a step.
func reviewIndex(steps []sv.Step) int {
	return len(steps) - 1
}

// stepModel wraps a step's huh form. esc means "go back", and leaving the step
// in any way blanks the view, so the next screen replaces this one instead of
// stacking under it.
type stepModel struct {
	screen   screen
	sf       stepForm
	done     bool
	back     bool
	maxWidth int
	// shownErr is the validation error on screen. Typing hides it; it comes
	// back once the user pauses for validationDelay, and enter always checks.
	shownErr error
	typed    int
	// top is the first choice row on screen in a list longer than the
	// screen, tracked the way huh scrolls (just enough to keep the cursor
	// in view) so the rows hidden above and below can be counted.
	top int
}

// validationDelay is how long typing must pause before a text answer is
// checked and its error shown.
const validationDelay = 400 * time.Millisecond

// validateMsg asks to check the text as it was after keystroke number typed.
type validateMsg struct{ typed int }

func newStepModel(sc screen) *stepModel {
	field := sc.field
	if field.Kind == sv.FieldReview {
		field = reviewField(sc)
		sc.field.Choices = field.Choices
	}
	m := &stepModel{screen: sc, sf: buildStepForm(field)}
	keys := wizardKeyMap()
	keys.Select.Filter.SetEnabled(sc.filterable())
	m.sf.form = m.sf.form.WithTheme(devcontainerTheme()).WithShowHelp(false).WithKeyMap(keys)
	m.followCursor()
	return m
}

func (m *stepModel) Init() tea.Cmd { return m.sf.form.Init() }

func (m *stepModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.maxWidth = msg.Width
	case validateMsg:
		if msg.typed == m.typed {
			m.shownErr = m.textError()
		}
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			if m.filtering() {
				return m, m.clearFilter(msg)
			}
			m.back = true
			m.done = true
			return m, tea.Quit
		case "enter":
			if m.shownErr = m.textError(); m.shownErr != nil {
				return m, nil
			}
		}
	}
	before := m.text()
	newForm, cmd := m.sf.form.Update(msg)
	m.sf.form = newForm.(*huh.Form)
	if m.sf.form.State == huh.StateCompleted || m.sf.form.State == huh.StateAborted {
		m.done = true
		return m, tea.Quit
	}
	m.followCursor()
	if m.text() != before {
		m.typed++
		m.shownErr = nil
		typed := m.typed
		cmd = tea.Batch(cmd, tea.Tick(validationDelay, func(time.Time) tea.Msg { return validateMsg{typed: typed} }))
	}
	return m, cmd
}

// filtering reports whether the user is typing a filter for the list.
func (m *stepModel) filtering() bool {
	return m.sf.filtering != nil && m.sf.filtering()
}

// clearFilter ends filtering and shows the whole list again, scrolled to its
// top with the cursor on the first choice. huh's first esc only stops the
// typing and its second clears the filter; after that huh keeps the cursor at
// its filtered position, so going to the top puts the cursor, the rows on
// screen and the scroll marks back in step.
func (m *stepModel) clearFilter(esc tea.KeyPressMsg) tea.Cmd {
	var cmds []tea.Cmd
	for _, msg := range []tea.Msg{esc, esc, tea.KeyPressMsg{Code: tea.KeyHome}} {
		newForm, cmd := m.sf.form.Update(msg)
		m.sf.form = newForm.(*huh.Form)
		cmds = append(cmds, cmd)
	}
	m.top = 0
	return tea.Batch(cmds...)
}

func (m *stepModel) filterMode() filterMode {
	switch {
	case m.filtering():
		return filterTyping
	case m.screen.filterable():
		return filterOffered
	default:
		return filterNone
	}
}

func (m *stepModel) text() string {
	if m.sf.text == nil {
		return ""
	}
	return *m.sf.text
}

// textError checks the text answer, if the step has one to check.
func (m *stepModel) textError() error {
	if m.sf.text == nil || m.screen.field.Validate == nil {
		return nil
	}
	return m.screen.field.Validate(*m.sf.text)
}

func (m *stepModel) preview() []string {
	if m.sf.text == nil || m.screen.field.Preview == nil {
		return nil
	}
	return m.screen.field.Preview(*m.sf.text)
}

func (m *stepModel) View() tea.View {
	if m.done {
		if m.screen.lone && !m.back && m.sf.form.State == huh.StateCompleted {
			return tea.NewView(renderEcho(m.screen.field, m.sf.value()))
		}
		return tea.NewView("")
	}
	above, below := m.hiddenRows()
	return tea.NewView(renderStep(m.screen, m.sf.form.View(), stepExtras{
		scrollable: m.sf.visible > 0,
		above:      above,
		below:      below,
		hovered:    m.hoveredDescription(),
		preview:    m.preview(),
		err:        m.shownErr,
		filter:     m.filterMode(),
	}, m.maxWidth))
}

// hoveredIndex is the position of the hovered choice, or -1.
func (m *stepModel) hoveredIndex() int {
	if m.sf.hovered == nil {
		return -1
	}
	value, ok := m.sf.hovered()
	if !ok {
		return -1
	}
	for i, c := range m.screen.field.Choices {
		if c.Value == value {
			return i
		}
	}
	return -1
}

func (m *stepModel) hoveredDescription() string {
	if i := m.hoveredIndex(); i >= 0 {
		return m.screen.field.Choices[i].Description
	}
	return ""
}

// followCursor scrolls top just enough to keep the hovered row on screen.
func (m *stepModel) followCursor() {
	cursor := m.hoveredIndex()
	if m.sf.visible == 0 || cursor < 0 || m.filtering() {
		return
	}
	if cursor < m.top {
		m.top = cursor
	}
	if cursor >= m.top+m.sf.visible {
		m.top = cursor - m.sf.visible + 1
	}
}

// hiddenRows counts the choices scrolled out of view above and below.
func (m *stepModel) hiddenRows() (above, below int) {
	if m.sf.visible == 0 {
		return 0, 0
	}
	return m.top, max(len(m.screen.field.Choices)-m.top-m.sf.visible, 0)
}

// runScreen is the real terminal renderer behind Stepper.Run.
func runScreen(sc screen) (any, outcome, error) {
	// Tiny delay to let the TTY driver/terminal state settle between sequential programs.
	time.Sleep(50 * time.Millisecond)

	settleColours()
	finalModel, err := tea.NewProgram(newStepModel(sc)).Run()
	if err != nil {
		return nil, outcomeCancel, err
	}
	m := finalModel.(*stepModel)
	if m.back {
		return nil, outcomeBack, nil
	}
	if m.sf.form.State == huh.StateAborted {
		return nil, outcomeCancel, nil
	}
	if sc.field.Kind == sv.FieldReview {
		choice, _ := m.sf.value().(string)
		value, oc := reviewOutcome(choice)
		return value, oc, nil
	}
	return m.sf.value(), outcomeNext, nil
}

// stepForm is a field's huh form plus accessors to what it holds: the bound
// answer (read once the form completes), the hovered choice of a list, and the
// live text of an input.
type stepForm struct {
	form    *huh.Form
	value   func() any
	hovered func() (string, bool)
	text    *string
	// filtering reports whether a list is being filtered by typing.
	filtering func() bool
	// visible is how many choice rows a scrolling list shows at once; 0
	// when every choice fits.
	visible int
}

// maxVisibleChoices caps how many rows of a long list show at once; the rest
// scroll, so the header and the help above stay on screen.
const maxVisibleChoices = 10

// listHeight is the explicit height of a list field: one row per choice,
// capped. huh sizes an unbounded multiselect by subtracting the title and
// description from the rows, hiding choices, so every list gets an explicit
// height and the step's title and help are drawn outside the field.
func listHeight(f sv.Field) int {
	return min(max(len(f.Choices), 1), maxVisibleChoices)
}

// buildStepForm constructs the huh form for a field: only the widget. The
// step's Title and Description are drawn by renderStep, and the validation of
// text input is checked by the step model on every keystroke.
func buildStepForm(f sv.Field) stepForm {
	switch f.Kind {
	case sv.FieldMultiselect:
		init, _ := f.Initial.([]string)
		opts := make([]huh.Option[string], len(f.Choices))
		for i, c := range f.Choices {
			opts[i] = huh.NewOption(c.Label, c.Value).Selected(contains(init, c.Value))
		}
		var res []string
		field := huh.NewMultiSelect[string]().Options(opts...).Value(&res).Height(listHeight(f))
		return stepForm{
			form:    huh.NewForm(huh.NewGroup(field)),
			value:   func() any { return res },
			hovered: field.Hovered,
			visible: scrollRows(f, 0),
		}
	case sv.FieldConfirm:
		res, _ := f.Initial.(bool)
		field := huh.NewConfirm().Value(&res)
		return stepForm{form: huh.NewForm(huh.NewGroup(field)), value: func() any { return res }}
	case sv.FieldInput:
		res, _ := f.Initial.(string)
		field := huh.NewInput().Value(&res)
		return stepForm{form: huh.NewForm(huh.NewGroup(field)), value: func() any { return res }, text: &res}
	default: // FieldSelect
		res, _ := f.Initial.(string)
		opts := make([]huh.Option[string], len(f.Choices))
		for i, c := range f.Choices {
			opts[i] = huh.NewOption(c.Label, c.Value)
		}
		field := huh.NewSelect[string]().Options(opts...).Value(&res)
		// An unbounded select sizes itself to its rows; only a long one is
		// capped, and then huh keeps one of the capped lines for its title.
		if len(f.Choices) > maxVisibleChoices {
			field = field.Height(listHeight(f))
		}
		if f.Validate != nil {
			field = field.Validate(f.Validate)
		}
		return stepForm{
			form:      huh.NewForm(huh.NewGroup(field)),
			value:     func() any { return res },
			hovered:   field.Hovered,
			filtering: field.GetFiltering,
			visible:   scrollRows(f, selectTitleRow),
		}
	}
}

// selectTitleRow is the row huh's select keeps for its title out of a
// capped height, even when the title is drawn elsewhere.
const selectTitleRow = 1

// scrollRows is how many choices a list longer than the screen shows at once
// (its capped height less the rows huh reserves), or 0 when all fit.
func scrollRows(f sv.Field, reserved int) int {
	if len(f.Choices) <= maxVisibleChoices {
		return 0
	}
	return listHeight(f) - reserved
}

// wizardKeyMap is huh's default without list filtering: a filtered list
// shows rows the scroll marks cannot count. Only a lone long select turns it
// back on (screen.filterable).
func wizardKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Select.Filter.SetEnabled(false)
	km.MultiSelect.Filter.SetEnabled(false)
	return km
}
