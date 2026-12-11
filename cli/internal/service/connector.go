package service

// Option is a single selectable choice presented by a Prompter. Value is the
// stable identity returned on selection; Label is what the user sees;
// Description is the optional help shown while the choice is hovered.
type Option struct {
	Value       string
	Label       string
	Description string
}

// Reporter is the output side of the service↔cli boundary: services emit
// progress and results through it and never touch the terminal directly.
type Reporter interface {
	Info(format string, args ...any)
	Warn(format string, args ...any)
	Success(format string, args ...any)
	Error(format string, args ...any)
	Fatal(format string, args ...any)
	Debug(format string, args ...any)
}

// Prompter is the input side of the boundary: services request user decisions
// through it. Implementations live in cli/ui; aborts surface as an error the
// caller maps to cancellation.
type Prompter interface {
	Ask(prompt string) (string, error)
	Confirm(prompt string) (bool, error)
	Select(prompt string, choices []Option, initial Option) (Option, error)
	Multiselect(prompt string, choices []Option, initial []Option) ([]Option, error)
	Wizard(build func(*State) []Step) (*State, error)
}

// FieldPrompter is an optional capability of a Prompter: asking one Field on
// its own, with its help, validation and preview. A service asks through
// confirmField, which falls back to the plain Prompter method when the
// prompter lacks it (test fakes, for instance).
type FieldPrompter interface {
	Prompt(f Field) (any, error)
}

// confirmField asks a FieldConfirm through p, with its help when p can show
// it and as a bare Confirm otherwise.
func confirmField(p Prompter, f Field) (bool, error) {
	fp, ok := p.(FieldPrompter)
	if !ok {
		return p.Confirm(f.Title)
	}
	answer, err := fp.Prompt(f)
	if err != nil {
		return false, err
	}
	yes, _ := answer.(bool)
	return yes, nil
}
