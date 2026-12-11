package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	sv "github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// screen is everything one wizard screen shows: the field, where it sits in
// the run and, for the review, the answers given so far.
type screen struct {
	field    sv.Field
	position int // 1-based, among the steps that ask something
	total    int
	sections []string // every section of the run, in order
	review   []reviewEntry
	esc      string // what esc does here: escBack, escCancel or escToReview
	// lone marks a single prompt asked outside a wizard: it has no progress
	// header, and its echo stays on screen once answered.
	lone bool
}

// loneScreen is the screen of a single prompt outside a wizard. A filterable
// list gets its labels without colour codes: huh filters on the raw label, so
// the digits of an escape sequence would match what the user types.
func loneScreen(f sv.Field) screen {
	sc := screen{field: f, position: 1, total: 1, esc: escCancel, lone: true}
	if sc.filterable() {
		choices := make([]sv.Option, len(f.Choices))
		for i, c := range f.Choices {
			c.Label = ansi.Strip(c.Label)
			choices[i] = c
		}
		sc.field.Choices = choices
	}
	return sc
}

// filterable reports whether the list can be filtered by typing: only a lone
// select longer than the screen. The wizard never filters, because a filtered
// list shows rows the scroll marks cannot count.
func (sc screen) filterable() bool {
	return sc.lone && sc.field.Kind == sv.FieldSelect && len(sc.field.Choices) > maxVisibleChoices
}

// reviewEntry is one answered step as the review lists it.
type reviewEntry struct {
	key     string
	section string
	title   string
	answer  string
}

func newScreen(steps []sv.Step, state *sv.State, index int) screen {
	fields := make([]sv.Field, len(steps))
	for i, step := range steps {
		fields[i] = step.Build(state)
	}
	sc := screen{field: fields[index], position: index + 1, total: len(steps)}
	for i, f := range fields {
		if f.Kind == sv.FieldReview {
			sc.total--
			continue
		}
		if f.Section != "" && !containsSection(sc.sections, f.Section) {
			sc.sections = append(sc.sections, f.Section)
		}
		if sc.field.Kind == sv.FieldReview && i < index {
			sc.review = append(sc.review, reviewEntry{
				key:     steps[i].Key,
				section: f.Section,
				title:   f.Title,
				answer:  formatAnswer(f, answerOf(state, steps[i].Key, f.Kind)),
			})
		}
	}
	return sc
}

func containsSection(sections []string, s string) bool {
	for _, v := range sections {
		if v == s {
			return true
		}
	}
	return false
}

func answerOf(state *sv.State, key string, kind sv.FieldKind) any {
	switch kind {
	case sv.FieldMultiselect:
		return state.Strings(key)
	case sv.FieldConfirm:
		return state.Bool(key)
	default:
		return state.String(key)
	}
}

// formatAnswer renders an answer the way the user picked it: choice labels
// rather than values.
func formatAnswer(f sv.Field, value any) string {
	switch f.Kind {
	case sv.FieldMultiselect:
		values, _ := value.([]string)
		var labels []string
		for _, v := range values {
			labels = append(labels, choiceLabel(f.Choices, v))
		}
		if len(labels) == 0 {
			return "none"
		}
		return strings.Join(labels, ", ")
	case sv.FieldConfirm:
		if yes, _ := value.(bool); yes {
			return "yes"
		}
		return "no"
	case sv.FieldSelect:
		v, _ := value.(string)
		return choiceLabel(f.Choices, v)
	default:
		v, _ := value.(string)
		if v == "" {
			return "(empty)"
		}
		return v
	}
}

func choiceLabel(choices []sv.Option, value string) string {
	for _, c := range choices {
		if c.Value == value {
			return c.Label
		}
	}
	return value
}

// ── Rendering ─────────────────────────────────────────────────────

var (
	styleStepCounter    = lipgloss.NewStyle().Foreground(ColorSubtle)
	styleSectionDone    = lipgloss.NewStyle().Foreground(ColorSuccess)
	styleSectionCurrent = lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true).Underline(true)
	styleSectionNext    = lipgloss.NewStyle().Foreground(ColorSubtle)
	styleHovered        = lipgloss.NewStyle().Foreground(ColorInfo).Italic(true)
	styleStepTitle      = lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true)
	styleStepHelp       = lipgloss.NewStyle().Foreground(ColorSubtle)
	styleLiveError      = lipgloss.NewStyle().Foreground(ColorWarning)
	stylePreview        = lipgloss.NewStyle().Foreground(ColorInfo)
)

// renderHeader is the progress line: the section breadcrumb, then the step
// counter (the review shows no counter, it is past the last step).
func renderHeader(sc screen) string {
	current := sc.field.Section
	reached := false
	parts := make([]string, 0, len(sc.sections))
	for _, s := range sc.sections {
		switch {
		case s == current:
			reached = true
			parts = append(parts, styleSectionCurrent.Render(s))
		case reached:
			parts = append(parts, styleSectionNext.Render(s))
		default:
			parts = append(parts, styleSectionDone.Render("✓ "+s))
		}
	}
	if sc.field.Kind == sv.FieldReview {
		parts = append(parts, styleSectionCurrent.Render(sv.SectionReview))
		return strings.Join(parts, styleSectionNext.Render(" › "))
	}
	counter := styleStepCounter.Render(fmt.Sprintf("Step %d of %d", sc.position, sc.total))
	return strings.Join(parts, styleSectionNext.Render(" › ")) + "  " + counter
}

// filterMode is what typing to filter a list can do on a screen.
type filterMode int

const (
	filterNone    filterMode = iota // the list cannot be filtered
	filterOffered                   // "/" starts filtering
	filterTyping                    // the user is typing the filter
)

// keyFooter is the single key-help line of a screen; esc names what it does
// there (go back, cancel on the first step, or return to the review), unless
// the user is typing a filter, which esc clears.
func keyFooter(kind sv.FieldKind, esc string, filter filterMode) string {
	if esc == "" {
		esc = escBack
	}
	escHelp := " · esc " + esc + " · ctrl+c quit"
	switch filter {
	case filterTyping:
		return "type to filter · ↑/↓ move · enter choose · esc clear filter · ctrl+c quit"
	case filterOffered:
		return "↑/↓ move · / filter · enter choose" + escHelp
	}
	switch kind {
	case sv.FieldMultiselect:
		return "↑/↓ move · space check · enter confirm" + escHelp
	case sv.FieldConfirm:
		return "←/→ choose · enter confirm · y/n answer at once" + escHelp
	case sv.FieldInput:
		return "type the value · enter confirm" + escHelp
	case sv.FieldReview:
		return "↑/↓ move · enter confirm or edit the highlighted answer" + escHelp
	default:
		return "↑/↓ move · enter choose" + escHelp
	}
}

// stepExtras is what a screen shows under its widget besides the footer.
type stepExtras struct {
	scrollable   bool     // the list is longer than the screen
	above, below int      // choices scrolled out of view
	hovered      string   // help of the hovered choice
	preview      []string // the typed answer spelled out
	err          error    // validation error of the typed answer
	filter       filterMode
}

// renderStep lays out a screen: progress header, the step's title and help,
// the widget, the typed answer spelled out, then the validation error or the
// hovered choice's help, and the key footer.
func renderStep(sc screen, form string, extras stepExtras, width int) string {
	var b strings.Builder
	if !sc.lone {
		b.WriteString(renderHeader(sc))
		b.WriteString("\n\n")
	}
	b.WriteString(wrap(styleStepTitle, sc.field.Title, width))
	b.WriteString("\n")
	if sc.field.Description != "" {
		b.WriteString(wrap(styleStepHelp, sc.field.Description, width))
		b.WriteString("\n")
	}
	// While filtering, the list shows only the matching rows, which the
	// scroll marks cannot count: they give way to blank lines, so the layout
	// stays still.
	above, below := extras.above, extras.below
	if extras.filter == filterTyping {
		above, below = 0, 0
	}
	if extras.scrollable {
		b.WriteString(scrollMark("↑", above))
	}
	b.WriteString(trimBlankTail(form))
	b.WriteString("\n")
	if extras.scrollable {
		b.WriteString(scrollMark("↓", below))
	}
	for _, line := range extras.preview {
		b.WriteString(wrap(stylePreview, "  ↳ "+line, width))
		b.WriteString("\n")
	}
	if extras.err != nil {
		b.WriteString(wrap(styleLiveError, "✗ "+extras.err.Error(), width))
		b.WriteString("\n")
	} else if extras.hovered != "" {
		b.WriteString(wrap(styleHovered, "↳ "+extras.hovered, width))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(hintStyle.Render(keyFooter(sc.field.Kind, sc.esc, extras.filter)))
	b.WriteString("\n")
	return b.String()
}

// scrollMark is the line above or below a scrolling list counting the
// choices out of view that way; an empty line keeps the layout still when
// there are none.
func scrollMark(arrow string, hidden int) string {
	if hidden == 0 {
		return "\n"
	}
	return hintStyle.Render(fmt.Sprintf("  %s %d more", arrow, hidden)) + "\n"
}

// trimBlankTail drops the trailing lines of a form that hold nothing but its
// border: huh pads a height-capped list to its full height.
func trimBlankTail(form string) string {
	lines := strings.Split(strings.TrimRight(form, "\n"), "\n")
	for len(lines) > 1 && strings.Trim(ansi.Strip(lines[len(lines)-1]), "┃ ") == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// renderEcho is what a lone prompt leaves on screen once answered: its title
// and the answer, so the scrollback keeps what was chosen.
func renderEcho(f sv.Field, value any) string {
	return styleSectionDone.Render("✓ ") + styleStepTitle.Render(f.Title) + " " + styleStepHelp.Render(formatAnswer(f, value)) + "\n"
}

func wrap(style lipgloss.Style, s string, width int) string {
	if width > 4 {
		style = style.Width(width - 2)
	}
	return style.Render(s)
}

// ── Review ────────────────────────────────────────────────────────

const (
	reviewActionConfirm = "\x00confirm"
	reviewActionCancel  = "\x00cancel"
)

// reviewChoices turns the answers into the review list: confirm first, one
// "Section › Title: answer" row per step to edit it, cancel last. Each row's
// hover help repeats the answer untruncated. A review field may name its
// confirm row with a ReviewConfirm choice; the init wizard's is the default.
func reviewChoices(sc screen) []sv.Option {
	confirm := sv.Option{Label: "✓ Confirm and generate", Description: "Write the devcontainer with these answers."}
	for _, c := range sc.field.Choices {
		if c.Value == sv.ReviewConfirm {
			confirm = c
		}
	}
	confirm.Value = reviewActionConfirm
	choices := []sv.Option{confirm}
	for _, e := range sc.review {
		choices = append(choices, sv.Option{
			Value:       e.key,
			Label:       fmt.Sprintf("%s › %s: %s", e.section, e.title, truncate(e.answer, 48)),
			Description: "Edit — currently " + e.answer,
		})
	}
	return append(choices, sv.Option{
		Value:       reviewActionCancel,
		Label:       "✗ Cancel",
		Description: "Quit without writing anything.",
	})
}

func truncate(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}

// reviewOutcome maps the chosen review row to the Stepper's navigation.
func reviewOutcome(choice string) (any, outcome) {
	switch choice {
	case reviewActionConfirm:
		return sv.ReviewConfirm, outcomeNext
	case reviewActionCancel:
		return nil, outcomeCancel
	default:
		return choice, outcomeEdit
	}
}

// reviewField is the select the review screen runs.
func reviewField(sc screen) sv.Field {
	return sv.Field{
		Kind:        sv.FieldSelect,
		Section:     sc.field.Section,
		Title:       sc.field.Title,
		Description: sc.field.Description,
		Choices:     reviewChoices(sc),
		Initial:     reviewActionConfirm,
	}
}
