package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	sv "github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

func longChoices(n int) []sv.Option {
	choices := make([]sv.Option, n)
	for i := range choices {
		v := fmt.Sprintf("c%02d", i)
		choices[i] = sv.Option{Value: v, Label: v, Description: "help of " + v}
	}
	return choices
}

// A lone prompt is a wizard step without the progress header: the title,
// the hovered choice's help and a footer whose esc cancels.
func TestLonePromptShowsHelpWithoutProgress(t *testing.T) {
	m := newStepModel(loneScreen(selectScreen().field))
	m.Init()
	got := viewText(m)
	for _, want := range []string{"Build mode", "Where the image comes from.", "Second choice explained.", "esc cancel"} {
		if !strings.Contains(got, want) {
			t.Errorf("view lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"Step ", "Project", "/ filter"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("lone short select shows %q:\n%s", unwanted, got)
		}
	}
}

// An answered lone prompt leaves its title and the chosen label on screen;
// a cancelled one leaves nothing.
func TestLonePromptEchoesTheAnswer(t *testing.T) {
	m := newStepModel(loneScreen(selectScreen().field))
	m.Init()
	send(m, key("enter"))
	if got := viewText(m); !strings.Contains(got, "✓ Build mode beta") {
		t.Errorf("echo = %q, want the title and the chosen label", got)
	}

	m = newStepModel(loneScreen(selectScreen().field))
	m.Init()
	send(m, key("esc"))
	if got := viewText(m); got != "" {
		t.Errorf("view after esc = %q, want empty", got)
	}
}

func TestAskLoneMapsLeavingToErrCancelled(t *testing.T) {
	field := sv.Field{Kind: sv.FieldInput, Title: "Name"}
	for _, oc := range []outcome{outcomeBack, outcomeCancel} {
		_, err := askLone(field, func(screen) (any, outcome, error) { return nil, oc, nil })
		if !errors.Is(err, ErrCancelled) {
			t.Errorf("outcome %v: err = %v, want ErrCancelled", oc, err)
		}
	}
	var seen screen
	value, err := askLone(field, func(sc screen) (any, outcome, error) {
		seen = sc
		return "x", outcomeNext, nil
	})
	if err != nil || value != "x" {
		t.Errorf("answered: value %v err %v, want x and no error", value, err)
	}
	if !seen.lone || seen.esc != escCancel {
		t.Errorf("screen lone=%v esc=%q, want a lone screen whose esc cancels", seen.lone, seen.esc)
	}
}

// A lone text prompt checks its validator like a wizard step: enter refuses
// an invalid value and shows why.
func TestLoneInputRefusesAnInvalidValue(t *testing.T) {
	m := newStepModel(loneScreen(sv.Field{Kind: sv.FieldInput, Title: "Ref", Validate: func(s string) error {
		if s == "" {
			return errors.New("ref cannot be empty")
		}
		return nil
	}}))
	m.Init()
	send(m, key("enter"))
	if m.done {
		t.Fatal("enter accepted an invalid value")
	}
	if got := viewText(m); !strings.Contains(got, "ref cannot be empty") {
		t.Errorf("view lacks the error:\n%s", got)
	}
}

// A lone long select filters by typing: while filtering the scroll marks give
// way and esc clears the filter instead of cancelling; after it the list is
// whole again, from its top, with marks that match.
func TestLoneLongSelectFiltersAndEscClearsTheFilter(t *testing.T) {
	m := newStepModel(loneScreen(sv.Field{Kind: sv.FieldSelect, Title: "Container", Choices: longChoices(15), Initial: "c12"}))
	m.Init()
	if got := viewText(m); !strings.Contains(got, "/ filter") {
		t.Fatalf("footer does not offer the filter:\n%s", got)
	}

	send(m, key("/"))
	send(m, key("1"))
	send(m, key("4"))
	got := viewText(m)
	if !strings.Contains(got, "esc clear filter") {
		t.Errorf("filtering footer lacks esc clear filter:\n%s", got)
	}
	if scrollMarks.MatchString(got) {
		t.Errorf("scroll marks shown while filtering:\n%s", got)
	}
	if !strings.Contains(got, "c14") || strings.Contains(got, "c13") {
		t.Errorf("filter 14 does not narrow the list:\n%s", got)
	}

	send(m, key("esc"))
	if m.done {
		t.Fatal("esc while filtering cancelled the prompt")
	}
	got = viewText(m)
	if !strings.Contains(got, "/ filter") || !strings.Contains(got, "▸ c00") {
		t.Errorf("after clearing, want the whole list from its top:\n%s", got)
	}
	if marks := strings.Join(scrollMarks.FindAllString(got, -1), ""); marks != "↓ 6 more" {
		t.Errorf("marks after clearing = %q, want ↓ 6 more:\n%s", marks, got)
	}

	send(m, key("esc"))
	if !m.done || !m.back {
		t.Error("esc after clearing the filter did not cancel")
	}
}

// The wizard never filters: a filtered list would show rows its scroll marks
// cannot count.
func TestWizardLongSelectDoesNotFilter(t *testing.T) {
	m := newStepModel(screen{field: sv.Field{Kind: sv.FieldSelect, Title: "Pick", Choices: longChoices(15)}, position: 1, total: 2})
	m.Init()
	send(m, key("/"))
	got := viewText(m)
	if m.filtering() || strings.Contains(got, "filter") {
		t.Errorf("wizard select filters:\n%s", got)
	}
}

// huh filters on the raw label, so a filterable list drops colour codes from
// its labels: typing a digit must not match an escape sequence.
func TestLoneFilterableListDropsColourCodes(t *testing.T) {
	choices := longChoices(15)
	choices[3].Label = "\x1b[38;5;2mc03\x1b[0m"
	sc := loneScreen(sv.Field{Kind: sv.FieldSelect, Title: "Pick", Choices: choices})
	if got := sc.field.Choices[3].Label; got != "c03" {
		t.Errorf("label = %q, want it without colour codes", got)
	}
	if choices[3].Label == "c03" {
		t.Error("loneScreen changed the caller's choices")
	}
}

// A review field can name its own confirm row (profile create saves, init
// generates); without one the init wording stays.
func TestReviewConfirmRowCanBeNamedByTheField(t *testing.T) {
	named := screen{field: sv.Field{Kind: sv.FieldReview, Choices: []sv.Option{{Value: sv.ReviewConfirm, Label: "✓ Confirm and save", Description: "Save it."}}}}
	first := reviewChoices(named)[0]
	if first.Label != "✓ Confirm and save" || first.Value != reviewActionConfirm {
		t.Errorf("confirm row = %+v, want the field's label with the confirm action", first)
	}
	if got := reviewChoices(screen{field: sv.Field{Kind: sv.FieldReview}})[0].Label; got != "✓ Confirm and generate" {
		t.Errorf("default confirm row = %q", got)
	}
}
