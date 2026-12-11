package ui

import (
	"errors"

	sv "github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// ErrCancelled is returned when the user aborts a prompt (esc or ctrl+c).
var ErrCancelled = errors.New("prompt cancelled")

// Prompt asks a single field outside a wizard, on the same screen a wizard
// step uses minus the progress header: its help, the hovered choice's help,
// scroll marks, a filter for a long select, the validation of typed text once
// the user pauses, and the key footer. esc cancels; there is no going back,
// that is exclusive to the wizard Stepper. The answer has the type the field
// kind binds: string, []string or bool.
func Prompt(f sv.Field) (any, error) {
	return askLone(f, runScreen)
}

// askLone runs a lone field on a screen runner, injected so tests need no
// TTY, and maps leaving it any way but answering to ErrCancelled.
func askLone(f sv.Field, runner stepRunner) (any, error) {
	value, oc, err := runner(loneScreen(f))
	if err != nil {
		return nil, err
	}
	if oc != outcomeNext {
		return nil, ErrCancelled
	}
	return value, nil
}

func contains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

func Multiselect(message string, choices []sv.Option, initial []sv.Option) ([]sv.Option, error) {
	initialValues := make([]string, len(initial))
	for i, c := range initial {
		initialValues[i] = c.Value
	}
	value, err := Prompt(sv.Field{Kind: sv.FieldMultiselect, Title: message, Choices: choices, Initial: initialValues})
	if err != nil {
		return nil, err
	}
	picked, _ := value.([]string)
	selected := make([]sv.Option, 0, len(picked))
	for _, c := range choices {
		if contains(picked, c.Value) {
			selected = append(selected, c)
		}
	}
	return selected, nil
}

func Select(message string, choices []sv.Option, initial sv.Option) (sv.Option, error) {
	value, err := Prompt(sv.Field{Kind: sv.FieldSelect, Title: message, Choices: choices, Initial: initial.Value})
	if err != nil {
		return sv.Option{}, err
	}
	picked, _ := value.(string)
	for _, c := range choices {
		if c.Value == picked {
			return c, nil
		}
	}
	return sv.Option{}, nil
}

func Input(message, initial string, validate func(string) error) (string, error) {
	value, err := Prompt(sv.Field{Kind: sv.FieldInput, Title: message, Initial: initial, Validate: validate})
	if err != nil {
		return "", err
	}
	text, _ := value.(string)
	return text, nil
}

func Confirm(message string, initial bool) (bool, error) {
	value, err := Prompt(sv.Field{Kind: sv.FieldConfirm, Title: message, Initial: initial})
	if err != nil {
		return false, err
	}
	yes, _ := value.(bool)
	return yes, nil
}
