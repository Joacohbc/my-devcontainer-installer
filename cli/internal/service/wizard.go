package service

// FieldKind selects which input widget a wizard step renders.
type FieldKind int

const (
	FieldSelect FieldKind = iota
	FieldMultiselect
	FieldInput
	FieldConfirm
	// FieldReview closes a wizard with a summary of every earlier answer, from
	// which the user confirms, cancels or jumps back to edit one step. Its
	// answer is ReviewConfirm; a prompter without a review screen just records
	// the field's Initial.
	FieldReview
)

// ReviewConfirm is the answer a FieldReview step records once confirmed.
const ReviewConfirm = "confirm"

// Sections group wizard steps into the parts of the setup the progress header
// names, in the order a run meets them.
const (
	SectionProject   = "Project"
	SectionModules   = "Modules"
	SectionOptions   = "Module options"
	SectionContainer = "Container"
	SectionSkills    = "Agent skills"
	SectionVariables = "Variables"
	SectionReview    = "Review"
)

// Field is the declarative description of a single wizard screen. A step's
// Build seeds Initial from prior answers so revisiting a step (via esc-back)
// shows the value the user last entered. Section names the part of the setup
// the step belongs to and Description explains, in a line or two, what the
// answer decides; the terminal prompter renders both, the service only
// declares them.
type Field struct {
	Kind        FieldKind
	Section     string
	Title       string
	Description string
	Choices     []Option
	Initial     any
	Validate    func(string) error
	// Preview spells out a text answer while it is typed, one line per item
	// (e.g. each port as host → container). Optional; input fields only.
	Preview func(string) []string
}

// Step is one wizard screen. Key identifies the answer in State; Build produces
// the field to render given the answers gathered so far.
type Step struct {
	Key   string
	Build func(s *State) Field
}

// State carries the answers collected so far. Keys are step Keys; values are
// typed per FieldKind (string / []string / bool). It is passed to every Build
// so steps can both seed themselves and branch on earlier answers.
type State struct {
	values map[string]any
}

// NewState returns an empty wizard State.
func NewState() *State { return &State{values: map[string]any{}} }

// Set records the answer for key. The wizard engine calls this as each step completes.
func (s *State) Set(key string, value any) { s.values[key] = value }

// Clone returns an independent copy of the answers, so a caller can try a
// change and restore the copy to undo it.
func (s *State) Clone() *State {
	c := NewState()
	for k, v := range s.values {
		c.values[k] = v
	}
	return c
}

// Without returns a copy of the answers lacking key: what a step would be
// seeded from if it had never been answered.
func (s *State) Without(key string) *State {
	c := s.Clone()
	delete(c.values, key)
	return c
}

// Has reports whether an answer was recorded for key.
func (s *State) Has(key string) bool { _, ok := s.values[key]; return ok }

// String returns the string answer for key (empty if absent/wrong type).
func (s *State) String(key string) string { v, _ := s.values[key].(string); return v }

// Strings returns the []string answer for key (nil if absent/wrong type).
func (s *State) Strings(key string) []string { v, _ := s.values[key].([]string); return v }

// Bool returns the bool answer for key (false if absent/wrong type).
func (s *State) Bool(key string) bool { v, _ := s.values[key].(bool); return v }
