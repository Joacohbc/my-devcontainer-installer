package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	sv "github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// A select field's Validate is enforced by the rendered form: a refused choice
// is reported and asked again, so service-level checks (such as the wizard
// refusing an unbuilt image) reach the user.
func TestBuildStepFormSelectAppliesValidate(t *testing.T) {
	field := sv.Field{
		Kind:    sv.FieldSelect,
		Title:   "Image:",
		Choices: []sv.Option{{Value: "unbuilt", Label: "unbuilt"}, {Value: "built", Label: "built"}},
		Initial: "unbuilt",
		Validate: func(v string) error {
			if v == "unbuilt" {
				return errors.New("image is not built")
			}
			return nil
		},
	}
	sf := buildStepForm(field)

	var out bytes.Buffer
	if err := sf.form.WithAccessible(true).WithInput(&lineReader{lines: []string{"1\n", "2\n"}}).WithOutput(&out).Run(); err != nil {
		t.Fatalf("form: %v", err)
	}
	if got := sf.value(); got != "built" {
		t.Errorf("value = %v, want the refused choice asked again", got)
	}
	if !strings.Contains(out.String(), "image is not built") {
		t.Errorf("output %q lacks the validation error", out.String())
	}
}

// lineReader hands out one line per Read, the way a terminal does, so each
// accessible prompt reads only its own answer.
type lineReader struct {
	lines []string
}

func (r *lineReader) Read(p []byte) (int, error) {
	if len(r.lines) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.lines[0])
	r.lines = r.lines[1:]
	return n, nil
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// send delivers msg and then the messages its commands produce, the way a
// running program would, skipping commands that block (timers, blinks).
func send(m *stepModel, msg tea.Msg) {
	queue := []tea.Msg{msg}
	for i := 0; i < 50 && len(queue) > 0; i++ {
		next := queue[0]
		queue = queue[1:]
		if batch, ok := next.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				queue = append(queue, runCmd(cmd)...)
			}
			continue
		}
		_, cmd := m.Update(next)
		queue = append(queue, runCmd(cmd)...)
	}
}

func runCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	out := make(chan tea.Msg, 1)
	go func() { out <- cmd() }()
	select {
	case msg := <-out:
		if msg == nil {
			return nil
		}
		return []tea.Msg{msg}
	case <-time.After(20 * time.Millisecond):
		return nil
	}
}

func viewText(m *stepModel) string { return ansi.Strip(m.View().Content) }

func selectScreen() screen {
	return screen{
		field: sv.Field{
			Kind:        sv.FieldSelect,
			Section:     sv.SectionProject,
			Title:       "Build mode",
			Description: "Where the image comes from.",
			Choices: []sv.Option{
				{Value: "a", Label: "alpha", Description: "First choice explained."},
				{Value: "b", Label: "beta", Description: "Second choice explained."},
			},
			Initial: "b",
		},
		position: 2,
		total:    5,
		sections: []string{sv.SectionProject, sv.SectionModules, sv.SectionContainer},
	}
}

// Leaving a step — back, forward or aborted — blanks its view, so the next
// screen replaces it instead of stacking under it with its own footer.
func TestStepModelBlanksItsViewOnLeaving(t *testing.T) {
	for _, k := range []string{"esc", "enter"} {
		t.Run(k, func(t *testing.T) {
			m := newStepModel(selectScreen())
			m.Init()
			if viewText(m) == "" {
				t.Fatal("view is empty before leaving")
			}
			send(m, key(k))
			if got := viewText(m); got != "" {
				t.Errorf("view after %s = %q, want empty", k, got)
			}
		})
	}
}

// A screen shows where the user is, what the question decides, what the
// hovered choice means and one footer with the keys that apply.
func TestStepModelRendersProgressHelpAndOneFooter(t *testing.T) {
	m := newStepModel(selectScreen())
	m.Init()
	got := viewText(m)

	for _, want := range []string{"Project", "Modules", "Step 2 of 5", "Build mode", "Where the image comes from.", "Second choice explained.", "enter choose"} {
		if !strings.Contains(got, want) {
			t.Errorf("view lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ Project") {
		t.Errorf("the current section is marked done:\n%s", got)
	}
	if n := strings.Count(got, "esc back"); n != 1 {
		t.Errorf("view has %d key footers, want 1:\n%s", n, got)
	}
	if strings.Contains(got, "First choice explained.") {
		t.Errorf("view shows the help of a choice that is not hovered:\n%s", got)
	}

	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if got := viewText(m); !strings.Contains(got, "First choice explained.") {
		t.Errorf("hovering alpha does not show its help:\n%s", got)
	}
}

// A text answer is checked once typing pauses: the error stays hidden while
// keys arrive, shows when the pause's check comes back, and enter checks at
// once and refuses an invalid value.
func TestStepModelValidatesInputAfterAPause(t *testing.T) {
	sc := screen{
		field: sv.Field{
			Kind:    sv.FieldInput,
			Section: sv.SectionContainer,
			Title:   "Ports",
			Validate: func(v string) error {
				if strings.Contains(v, "x") {
					return errors.New("not a port")
				}
				return nil
			},
			Preview: func(v string) []string { return []string{"preview of " + v} },
		},
		position: 1, total: 1,
	}
	m := newStepModel(sc)
	m.Init()
	m.Update(key("x"))
	got := viewText(m)
	if strings.Contains(got, "not a port") {
		t.Fatalf("the error shows while typing:\n%s", got)
	}
	if !strings.Contains(got, "preview of x") {
		t.Errorf("the typed value is not previewed:\n%s", got)
	}

	m.Update(validateMsg{typed: m.typed - 1})
	if strings.Contains(viewText(m), "not a port") {
		t.Fatal("a check for an older keystroke shows the error")
	}
	m.Update(validateMsg{typed: m.typed})
	if !strings.Contains(viewText(m), "not a port") {
		t.Fatalf("the error does not show after the pause:\n%s", viewText(m))
	}

	m.Update(key("y"))
	send(m, key("enter"))
	if m.done {
		t.Fatal("enter submitted an invalid value")
	}
	if !strings.Contains(viewText(m), "not a port") {
		t.Errorf("enter on an invalid value does not show the error:\n%s", viewText(m))
	}
}

// scripted answers each screen in turn and records what it was shown.
type scripted struct {
	moves   []move
	screens []screen
}

type move struct {
	value any
	oc    outcome
}

func (s *scripted) run(sc screen) (any, outcome, error) {
	s.screens = append(s.screens, sc)
	if len(s.moves) == 0 {
		return nil, outcomeCancel, errors.New("script ran out")
	}
	m := s.moves[0]
	s.moves = s.moves[1:]
	return m.value, m.oc, nil
}

// branchingWizard asks a mode, then a follow-up only the "deep" mode has, a
// name, and closes with a review.
func branchingWizard(s *sv.State) []sv.Step {
	steps := []sv.Step{
		{Key: "mode", Build: func(*sv.State) sv.Field {
			return sv.Field{Kind: sv.FieldSelect, Section: "One", Title: "Mode", Choices: []sv.Option{{Value: "flat", Label: "Flat"}, {Value: "deep", Label: "Deep"}}}
		}},
	}
	if s.String("mode") == "deep" {
		steps = append(steps, sv.Step{Key: "depth", Build: func(*sv.State) sv.Field {
			return sv.Field{Kind: sv.FieldInput, Section: "One", Title: "Depth"}
		}})
	}
	steps = append(steps,
		sv.Step{Key: "name", Build: func(*sv.State) sv.Field {
			return sv.Field{Kind: sv.FieldInput, Section: "Two", Title: "Name"}
		}},
		sv.Step{Key: "review", Build: func(*sv.State) sv.Field {
			return sv.Field{Kind: sv.FieldReview, Section: sv.SectionReview, Title: "Review"}
		}},
	)
	return steps
}

func TestStepperCountsOnlyQuestionsAndRecountsOnBranch(t *testing.T) {
	s := &scripted{moves: []move{
		{"deep", outcomeNext}, {"3", outcomeNext}, {"n", outcomeNext}, {sv.ReviewConfirm, outcomeNext},
	}}
	if _, err := NewStepper(branchingWizard).run(s.run); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[0].total; got != 2 {
		t.Errorf("first screen total = %d, want 2 (mode, name; review not counted)", got)
	}
	if got := s.screens[1].total; got != 3 {
		t.Errorf("after choosing deep total = %d, want 3", got)
	}
	if got := s.screens[1].sections; strings.Join(got, ",") != "One,Two" {
		t.Errorf("sections = %v, want [One Two]", got)
	}
}

func TestStepperBackDoesNotStoreTheAnswer(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext}, {"typed", outcomeBack}, {"flat", outcomeNext}, {"n", outcomeNext}, {sv.ReviewConfirm, outcomeNext},
	}}
	state, err := NewStepper(branchingWizard).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := state.String("name"); got != "n" {
		t.Errorf("name = %q, want the answer given after going back", got)
	}
}

// The review lists every answer with its label; editing one returns to the
// review once it is answered, and a step the edit made new is asked first.
func TestStepperReviewEditWalksNewStepsThenReturns(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext},
		{"n", outcomeNext},
		{"mode", outcomeEdit},
		{"deep", outcomeNext},
		{"3", outcomeNext}, // depth is new: asked before returning
		{sv.ReviewConfirm, outcomeNext},
	}}
	state, err := NewStepper(branchingWizard).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	firstReview := s.screens[2]
	if firstReview.field.Kind != sv.FieldReview {
		t.Fatalf("third screen = %q, want the review", firstReview.field.Title)
	}
	if len(firstReview.review) != 2 || firstReview.review[0].answer != "Flat" || firstReview.review[1].answer != "n" {
		t.Errorf("review entries = %+v, want mode=Flat and name=n", firstReview.review)
	}
	titles := []string{}
	for _, sc := range s.screens {
		titles = append(titles, sc.field.Title)
	}
	if want := "Mode,Name,Review,Mode,Depth,Review"; strings.Join(titles, ",") != want {
		t.Errorf("screens = %v, want %s (name is not asked again)", titles, want)
	}
	if state.String("mode") != "deep" || state.String("depth") != "3" || state.String("name") != "n" {
		t.Errorf("state = mode %q depth %q name %q", state.String("mode"), state.String("depth"), state.String("name"))
	}
}

// esc on the step picked from the review drops the edit and returns to the
// review, rather than going back further or cancelling at the first step.
func TestStepperEscDuringAnEditReturnsToTheReview(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext},
		{"n", outcomeNext},
		{"mode", outcomeEdit},
		{nil, outcomeBack},
		{sv.ReviewConfirm, outcomeNext},
	}}
	state, err := NewStepper(branchingWizard).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[len(s.screens)-1].field.Kind; got != sv.FieldReview {
		t.Errorf("after esc on the edited step the screen is %v, want the review", got)
	}
	if state.String("mode") != "flat" {
		t.Errorf("mode = %q, want the answer kept", state.String("mode"))
	}
}

// After an edit, a later step whose choices the edit changed is asked again:
// its old answer may name a choice that is gone.
func TestStepperEditAsksAgainAStepWhoseChoicesChanged(t *testing.T) {
	build := func(s *sv.State) []sv.Step {
		return []sv.Step{
			{Key: "lang", Build: func(*sv.State) sv.Field {
				return sv.Field{Kind: sv.FieldSelect, Section: "One", Title: "Lang", Choices: []sv.Option{{Value: "go"}, {Value: "node"}}}
			}},
			{Key: "cache", Build: func(s *sv.State) sv.Field {
				return sv.Field{Kind: sv.FieldMultiselect, Section: "Two", Title: "Cache", Choices: []sv.Option{{Value: s.String("lang") + "-cache"}}}
			}},
			{Key: "name", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldInput, Section: "Two", Title: "Name"} }},
			{Key: "review", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldReview, Title: "Review"} }},
		}
	}
	s := &scripted{moves: []move{
		{"go", outcomeNext},
		{[]string{"go-cache"}, outcomeNext},
		{"n", outcomeNext},
		{"lang", outcomeEdit},
		{"node", outcomeNext},
		{[]string{"node-cache"}, outcomeNext}, // choices changed: asked again
		{sv.ReviewConfirm, outcomeNext},       // name unchanged: skipped
	}}
	state, err := NewStepper(build).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := state.Strings("cache"); len(got) != 1 || got[0] != "node-cache" {
		t.Errorf("cache = %v, want the answer given after the edit", got)
	}
}

// A review row naming no current step leaves the user on the review.
func TestStepperEditOfAnUnknownStepStaysOnTheReview(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext}, {"n", outcomeNext}, {"gone", outcomeEdit}, {sv.ReviewConfirm, outcomeNext},
	}}
	if _, err := NewStepper(branchingWizard).run(s.run); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[3].field.Kind; got != sv.FieldReview {
		t.Errorf("screen after editing an unknown step = %v, want the review", got)
	}
}

func TestStepperCancelAtReview(t *testing.T) {
	s := &scripted{moves: []move{{"flat", outcomeNext}, {"n", outcomeNext}, {nil, outcomeCancel}}}
	if _, err := NewStepper(branchingWizard).run(s.run); !errors.Is(err, ErrCancelled) {
		t.Errorf("err = %v, want ErrCancelled", err)
	}
}

func TestReviewOutcomeMapsRows(t *testing.T) {
	cases := []struct {
		choice string
		value  any
		oc     outcome
	}{
		{reviewActionConfirm, sv.ReviewConfirm, outcomeNext},
		{reviewActionCancel, nil, outcomeCancel},
		{"name", "name", outcomeEdit},
	}
	for _, tc := range cases {
		value, oc := reviewOutcome(tc.choice)
		if value != tc.value || oc != tc.oc {
			t.Errorf("reviewOutcome(%q) = %v, %v; want %v, %v", tc.choice, value, oc, tc.value, tc.oc)
		}
	}
}

func TestFormatAnswerUsesLabels(t *testing.T) {
	choices := []sv.Option{{Value: "a", Label: "Alpha"}, {Value: "b", Label: "Beta"}}
	cases := []struct {
		field sv.Field
		value any
		want  string
	}{
		{sv.Field{Kind: sv.FieldSelect, Choices: choices}, "b", "Beta"},
		{sv.Field{Kind: sv.FieldMultiselect, Choices: choices}, []string{"a", "b"}, "Alpha, Beta"},
		{sv.Field{Kind: sv.FieldMultiselect, Choices: choices}, []string{}, "none"},
		{sv.Field{Kind: sv.FieldConfirm}, true, "yes"},
		{sv.Field{Kind: sv.FieldInput}, "", "(empty)"},
	}
	for _, tc := range cases {
		if got := formatAnswer(tc.field, tc.value); got != tc.want {
			t.Errorf("formatAnswer(%v, %v) = %q, want %q", tc.field.Kind, tc.value, got, tc.want)
		}
	}
}

// Every choice of a short list is on screen, whatever the length of the
// step's help: huh's multiselect would otherwise give the help's lines away
// from the list's rows.
func TestStepModelShowsEveryChoiceOfAShortList(t *testing.T) {
	for _, kind := range []sv.FieldKind{sv.FieldMultiselect, sv.FieldSelect} {
		var choices []sv.Option
		for _, label := range []string{"one", "two", "three", "four", "five", "six"} {
			choices = append(choices, sv.Option{Value: label, Label: "choice-" + label})
		}
		m := newStepModel(screen{field: sv.Field{
			Kind:        kind,
			Title:       "Pick",
			Description: strings.Repeat("A long help line that wraps. ", 8),
			Choices:     choices,
		}, position: 1, total: 1})
		m.Init()
		send(m, tea.WindowSizeMsg{Width: 80, Height: 36})
		got := viewText(m)
		for _, c := range choices {
			if !strings.Contains(got, c.Label) {
				t.Errorf("kind %v: view lacks %q:\n%s", kind, c.Label, got)
			}
		}
	}
}

func TestTrimBlankTailKeepsContent(t *testing.T) {
	got := trimBlankTail("┃ ▸ one\n┃   two\n┃ \n┃\n")
	if got != "┃ ▸ one\n┃   two" {
		t.Errorf("trimBlankTail = %q", got)
	}
}

var scrollMarks = regexp.MustCompile(`[↑↓] \d+ more`)

// A list longer than the screen says how many choices are out of view above
// and below, and the counts follow the cursor.
func TestStepModelCountsChoicesOutOfView(t *testing.T) {
	for _, kind := range []sv.FieldKind{sv.FieldMultiselect, sv.FieldSelect} {
		var choices []sv.Option
		for i := 0; i < 15; i++ {
			v := fmt.Sprintf("c%02d", i)
			choices = append(choices, sv.Option{Value: v, Label: v})
		}
		m := newStepModel(screen{field: sv.Field{Kind: kind, Title: "Pick", Choices: choices, Initial: "c00"}, position: 1, total: 1})
		m.Init()
		got := viewText(m)
		visible := m.sf.visible
		if scrollMarks.FindAllString(got, -1) == nil || strings.Join(scrollMarks.FindAllString(got, -1), ",") != fmt.Sprintf("↓ %d more", 15-visible) {
			t.Errorf("kind %v at the top: want only ↓ %d more:\n%s", kind, 15-visible, got)
		}
		for i := 0; i < 14; i++ {
			send(m, tea.KeyPressMsg{Code: tea.KeyDown})
		}
		got = viewText(m)
		if strings.Join(scrollMarks.FindAllString(got, -1), ",") != fmt.Sprintf("↑ %d more", 15-visible) {
			t.Errorf("kind %v at the bottom: want only ↑ %d more:\n%s", kind, 15-visible, got)
		}
		if !strings.Contains(got, "c14") || strings.Contains(got, "c00") {
			t.Errorf("kind %v: the rows on screen do not match the counts:\n%s", kind, got)
		}
	}
}

func TestShortListHasNoScrollMarks(t *testing.T) {
	m := newStepModel(selectScreen())
	m.Init()
	if got := viewText(m); scrollMarks.MatchString(got) {
		t.Errorf("a list that fits shows scroll marks:\n%s", got)
	}
}

// Editing the answer that seeds a later step (a profile pre-filling the
// modules) asks that step again even though its choices did not change: its
// old answer came from the previous seed.
func TestStepperEditAsksAgainAStepWhoseStartingValueChanged(t *testing.T) {
	presets := map[string]string{"web": "node", "data": "python"}
	build := func(s *sv.State) []sv.Step {
		return []sv.Step{
			{Key: "profile", Build: func(*sv.State) sv.Field {
				return sv.Field{Kind: sv.FieldSelect, Title: "Profile", Choices: []sv.Option{{Value: "web"}, {Value: "data"}}}
			}},
			{Key: "modules", Build: func(s *sv.State) sv.Field {
				initial := presets[s.String("profile")]
				if s.Has("modules") {
					initial = s.String("modules")
				}
				return sv.Field{Kind: sv.FieldSelect, Title: "Modules", Initial: initial, Choices: []sv.Option{{Value: "node"}, {Value: "python"}}}
			}},
			{Key: "review", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldReview} }},
		}
	}
	s := &scripted{moves: []move{
		{"web", outcomeNext}, {"node", outcomeNext},
		{"profile", outcomeEdit}, {"data", outcomeNext},
		{"python", outcomeNext},
		{sv.ReviewConfirm, outcomeNext},
	}}
	state, err := NewStepper(build).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[4].field.Title; got != "Modules" {
		t.Fatalf("after editing the profile the next screen is %q, want Modules asked again", got)
	}
	if state.String("modules") != "python" {
		t.Errorf("modules = %q, want the new answer", state.String("modules"))
	}
}

// Esc on the edited step undoes everything the edit did, even after it went
// forward to a new step and back: the review never shows a half-made change.
func TestStepperEscOnTheEditedStepUndoesTheEdit(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext}, {"n", outcomeNext},
		{"mode", outcomeEdit}, {"deep", outcomeNext},
		{nil, outcomeBack},
		{nil, outcomeBack},
		{sv.ReviewConfirm, outcomeNext},
	}}
	state, err := NewStepper(branchingWizard).run(s.run)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[len(s.screens)-1].field.Kind; got != sv.FieldReview {
		t.Fatalf("last screen is %v, want the review", got)
	}
	if state.String("mode") != "flat" || state.Has("depth") {
		t.Errorf("state after undoing the edit: mode=%q has depth=%v, want flat and no depth", state.String("mode"), state.Has("depth"))
	}
}

func TestStepperFooterNamesWhatEscDoes(t *testing.T) {
	s := &scripted{moves: []move{
		{"flat", outcomeNext}, {"n", outcomeNext},
		{"name", outcomeEdit}, {"m", outcomeNext},
		{sv.ReviewConfirm, outcomeNext},
	}}
	if _, err := NewStepper(branchingWizard).run(s.run); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := []string{escCancel, escBack, escBack, escToReview, escBack}
	for i, w := range want {
		if got := s.screens[i].esc; got != w {
			t.Errorf("screen %d (%s) esc = %q, want %q", i, s.screens[i].field.Title, got, w)
		}
	}
	if footer := keyFooter(sv.FieldInput, escCancel, filterNone); !strings.Contains(footer, "esc cancel") {
		t.Errorf("footer %q does not say esc cancels", footer)
	}
}

// A step seeded by an answer given after it (a later pick pre-checking an
// earlier list) is not asked again by an unrelated edit.
func TestStepperUnrelatedEditGoesStraightBackToTheReview(t *testing.T) {
	build := func(s *sv.State) []sv.Step {
		return []sv.Step{
			{Key: "name", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldInput, Title: "Name"} }},
			{Key: "langs", Build: func(s *sv.State) sv.Field {
				initial := []string{}
				if s.String("tool") == "android" {
					initial = []string{"java"}
				}
				return sv.Field{Kind: sv.FieldMultiselect, Title: "Langs", Initial: initial, Choices: []sv.Option{{Value: "java"}, {Value: "go"}}}
			}},
			{Key: "tool", Build: func(*sv.State) sv.Field {
				return sv.Field{Kind: sv.FieldSelect, Title: "Tool", Choices: []sv.Option{{Value: "android"}, {Value: "none"}}}
			}},
			{Key: "review", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldReview} }},
		}
	}
	s := &scripted{moves: []move{
		{"n", outcomeNext}, {[]string{"go"}, outcomeNext}, {"android", outcomeNext},
		{"name", outcomeEdit}, {"m", outcomeNext},
		{sv.ReviewConfirm, outcomeNext},
	}}
	if _, err := NewStepper(build).run(s.run); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := s.screens[5].field.Kind; got != sv.FieldReview {
		t.Errorf("after editing the name the screen is %q, want the review", s.screens[5].field.Title)
	}
}

// The order of a multiselect's starting value is not part of its seed.
func TestSeedIgnoresTheOrderOfAStartingSet(t *testing.T) {
	step := func(initial []string) sv.Step {
		return sv.Step{Key: "k", Build: func(*sv.State) sv.Field { return sv.Field{Kind: sv.FieldMultiselect, Initial: initial} }}
	}
	if seedOf(step([]string{"a", "b"}), sv.NewState()) != seedOf(step([]string{"b", "a"}), sv.NewState()) {
		t.Error("the same set in another order gives another seed")
	}
}

// A prefilled text answer is not reported invalid before the user acts.
func TestStepModelDoesNotValidateAPrefilledValueOnArrival(t *testing.T) {
	m := newStepModel(screen{field: sv.Field{Kind: sv.FieldInput, Title: "Ports", Initial: "bad", Validate: func(string) error { return errors.New("invalid port") }}, position: 1, total: 1})
	m.Init()
	if got := viewText(m); strings.Contains(got, "invalid port") {
		t.Errorf("error shown on arrival:\n%s", got)
	}
	send(m, key("enter"))
	if got := viewText(m); !strings.Contains(got, "invalid port") {
		t.Errorf("enter did not show the error:\n%s", got)
	}
}

// A list that opens with its cursor deep down counts the rows out of view
// to match the rows huh shows.
func TestStepModelCountsMatchRowsWhenOpeningDeep(t *testing.T) {
	for _, kind := range []sv.FieldKind{sv.FieldMultiselect, sv.FieldSelect} {
		var choices []sv.Option
		for i := 0; i < 15; i++ {
			v := fmt.Sprintf("c%02d", i)
			choices = append(choices, sv.Option{Value: v, Label: v})
		}
		m := newStepModel(screen{field: sv.Field{Kind: kind, Title: "Pick", Choices: choices, Initial: "c14"}, position: 2, total: 2})
		m.Init()
		got := viewText(m)
		rows := regexp.MustCompile(`c(\d\d)`).FindAllStringSubmatch(got, -1)
		if len(rows) == 0 {
			t.Fatalf("kind %v: no rows on screen:\n%s", kind, got)
		}
		first, last := rows[0][1], rows[len(rows)-1][1]
		firstN, _ := strconv.Atoi(first)
		lastN, _ := strconv.Atoi(last)
		if kind == sv.FieldSelect && !strings.Contains(got, "▸ c14") {
			t.Errorf("kind %v: the hovered row is not on screen:\n%s", kind, got)
		}
		want := ""
		if firstN > 0 {
			want = fmt.Sprintf("↑ %d more", firstN)
		}
		if lastN < 14 {
			want += fmt.Sprintf("↓ %d more", 14-lastN)
		}
		if marks := strings.Join(scrollMarks.FindAllString(got, -1), ""); marks != want {
			t.Errorf("kind %v: marks %q, want %q for rows c%s..c%s:\n%s", kind, marks, want, first, last, got)
		}
	}
}
