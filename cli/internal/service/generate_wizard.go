package service

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// modeChoiceCustomFromProfile is the wizard-only third mode-step option: still
// types.BuildModeCustom underneath (currentMode normalizes it), but it also
// triggers the profile-picker step that plain "custom" skips. It has no
// meaning past the wizard — reduce() never stores it, only the normalized
// BuildMode.
const modeChoiceCustomFromProfile = "custom-from-profile"

var modeChoiceLabels = map[string]string{
	string(types.BuildModeCustom):   "custom — pick modules yourself, build locally",
	modeChoiceCustomFromProfile:     "custom, from a profile — start from a saved module bundle, build locally",
	string(types.BuildModeProfiles): "profiles — skip the build, pull a pre-built image for a catalog profile",
	string(types.BuildModeImage):    "image — use a named image as-is, no build",
}

var modeChoiceDescriptions = map[string]string{
	string(types.BuildModeCustom):   "Choose every language, tool and service yourself; the image is built on this machine.",
	modeChoiceCustomFromProfile:     "Start with a profile's modules, skills and volumes pre-checked, then adjust them; built on this machine.",
	string(types.BuildModeProfiles): "Pull the ready-made image published for a catalog profile: fastest start, but its modules are fixed.",
	string(types.BuildModeImage):    "Run one of your own image definitions ('image create <name>') as it is; nothing is built.",
}

const (
	stepKeyWorkspace     = "workspace"
	stepKeyMode          = "mode"
	stepKeyProfile       = "profile"
	stepKeyVariant       = "variant"
	stepKeyImage         = "image"
	stepKeyImageDef      = "imageDef"
	stepKeySubnet        = "subnet"
	stepKeyPorts         = "ports"
	stepKeyVolumes       = "volumes"
	stepKeySharedVolumes = "sharedVolumes"
	stepKeySkillsEnabled = "skillsEnabled"
	stepKeySkillsMode    = "skillsMode"
	stepKeyReview        = "review"
)

const (
	// skillsPerPage caps one screen's worth of skills, so a category with dozens
	// of them is asked page by page instead of as one unreadable multiselect.
	skillsPerPage = 10
	// skipSkillCategory is the first choice of every skill page: it drops the
	// whole category, not just the page. ':' is outside the charset
	// domain.ValidateSkillID accepts, so it can never collide with a skill id.
	skipSkillCategory = "skip:category"
)

func categoryStepKey(c types.UICategory) string  { return "cat:" + string(c) }
func optionStepKey(entryID, optID string) string { return "opt:" + entryID + ":" + optID }
func envStepKey(name string) string              { return "env:" + name }

func skillStepKey(category types.SkillID, page int) string {
	return fmt.Sprintf("skills:%s:%d", category, page)
}

func choicesFromOption(o types.ModuleOption) []Option {
	choices := make([]Option, len(o.Choices))
	for i, c := range o.Choices {
		choices[i] = Option{Value: c.Value, Label: c.Label}
	}
	return choices
}

func defaultStrings(v any) []string {
	return types.CoerceStrings(v)
}

// ServiceOptionsOf returns the stored options for the compose service id within
// a config's service list.
func ServiceOptionsOf(services []types.SelectedService, id string) map[string]any {
	for _, s := range services {
		if string(s.ID) == id {
			return s.Options
		}
	}
	return map[string]any{}
}

func optionDefault(o types.ModuleOption, prevOpts map[string]any) any {
	if prevOpts != nil {
		if v, ok := prevOpts[o.ID]; ok && v != nil {
			return v
		}
	}
	return o.Default
}

func moduleOptionsOf(modules []types.SelectedModule, id string) map[string]any {
	for _, m := range modules {
		if string(m.ID) == id {
			return m.Options
		}
	}
	return map[string]any{}
}

func optionField(entryLabel string, o types.ModuleOption, initial any) Field {
	field := optionKindField(o, initial)
	field.Section = SectionOptions
	field.Title = o.Label
	field.Description = "Option of " + entryLabel + ". The pre-selected value is its default or your last answer."
	return field
}

func optionKindField(o types.ModuleOption, initial any) Field {
	switch o.Type {
	case types.ModuleOptionMultiselect:
		return Field{Kind: FieldMultiselect, Choices: choicesFromOption(o), Initial: defaultStrings(initial)}
	case types.ModuleOptionConfirm:
		// No is the wizard's answer to a yes/no it was told nothing about; an
		// option that wants otherwise says so in its Default.
		enabled, _ := initial.(bool)
		return Field{Kind: FieldConfirm, Initial: enabled}
	case types.ModuleOptionSelect:
		s, _ := initial.(string)
		return Field{Kind: FieldSelect, Choices: choicesFromOption(o), Initial: s}
	default:
		s, _ := initial.(string)
		return Field{Kind: FieldInput, Initial: s}
	}
}

func optionAnswer(s *State, key string, o types.ModuleOption) any {
	switch o.Type {
	case types.ModuleOptionMultiselect:
		return s.Strings(key)
	case types.ModuleOptionConfirm:
		return s.Bool(key)
	default:
		return s.String(key)
	}
}

// currentMode normalizes the raw wizard mode-choice answer (3 options: plain
// custom, custom-from-a-profile, or profiles) down to the 2 real
// types.BuildMode values used everywhere past this step. Only the literal
// "profiles" choice means profiles mode; every other raw value (including the
// unanswered "") is some flavor of custom.
func currentMode(s *State) types.BuildMode {
	switch s.String(stepKeyMode) {
	case string(types.BuildModeProfiles):
		return types.BuildModeProfiles
	case string(types.BuildModeImage):
		return types.BuildModeImage
	}
	return types.BuildModeCustom
}

func categoryChoices(c types.UICategory, mode types.BuildMode, selectedModules map[string]bool) []Option {
	var choices []Option
	for _, e := range catalog.SelectableByCategory()[c] {
		if !e.IsService && mode != types.BuildModeCustom {
			continue
		}
		if e.IsService {
			if svc := catalog.GetComposeService(types.ServiceID(e.ID)); svc != nil && svc.RequiresModule != "" && !selectedModules[string(svc.RequiresModule)] {
				continue
			}
		}
		choices = append(choices, Option{Value: e.ID, Label: e.Label, Description: e.Description})
	}
	return choices
}

func requiredModulesForSelected(selected map[string]bool) map[types.ModuleID]bool {
	reqs := map[types.ModuleID]bool{}
	var walk func(id types.ModuleID)
	walk = func(id types.ModuleID) {
		spec := catalog.GetDockerfileModule(id)
		if spec == nil {
			return
		}
		for _, req := range spec.Requires {
			if !reqs[req] {
				reqs[req] = true
				walk(req)
			}
		}
	}
	for id := range selected {
		walk(types.ModuleID(id))
		if svc := catalog.GetComposeService(types.ServiceID(id)); svc != nil && svc.RequiresModule != "" {
			if !reqs[svc.RequiresModule] {
				reqs[svc.RequiresModule] = true
				walk(svc.RequiresModule)
			}
		}
	}
	return reqs
}

func selectedEntryIDs(s *State) map[string]bool {
	set := map[string]bool{}
	for _, c := range catalog.CategoriesInOrder() {
		for _, id := range s.Strings(categoryStepKey(c)) {
			set[id] = true
		}
	}
	return set
}

func selectedModuleIDs(s *State) map[string]bool {
	set := map[string]bool{}
	for id := range selectedEntryIDs(s) {
		if catalog.GetDockerfileModule(types.ModuleID(id)) != nil {
			set[id] = true
		}
	}
	return set
}

func (w wizardContext) selectedEntryIDs(s *State) map[string]bool {
	set := map[string]bool{}
	for _, c := range catalog.CategoriesInOrder() {
		if s.Has(categoryStepKey(c)) {
			for _, id := range s.Strings(categoryStepKey(c)) {
				set[id] = true
			}
		} else if p, ok := w.pickedProfile(s); ok {
			for _, id := range profileCategoryIDs(p, c) {
				set[id] = true
			}
		} else if w.base != nil {
			for _, id := range baseCategoryIDs(w.base, c) {
				set[id] = true
			}
		}
	}
	return set
}

func (w wizardContext) selectedModuleIDs(s *State) map[string]bool {
	set := map[string]bool{}
	for id := range w.selectedEntryIDs(s) {
		if catalog.GetDockerfileModule(types.ModuleID(id)) != nil {
			set[id] = true
		}
	}
	return set
}

func baseCategoryIDs(base *types.DevcontainerConfig, c types.UICategory) []string {
	var ids []string
	for _, m := range base.Dockerfile.Modules {
		if spec := catalog.GetDockerfileModule(m.ID); spec != nil && spec.UICategory == c {
			ids = append(ids, string(m.ID))
		}
	}
	for _, s := range base.Compose.Services {
		if spec := catalog.GetComposeService(s.ID); spec != nil && spec.UICategory == c {
			ids = append(ids, string(s.ID))
		}
	}
	return ids
}

type wizardContext struct {
	base            *types.DevcontainerConfig
	workspace       string
	usedSubnets     []domain.CidrRange
	suggestedSubnet string
	// allProfiles is every known profile — built-in and the user's own — for
	// the "custom, from a profile" picker (profileStep). Unlike the module
	// category steps, which only ever offer catalog module ids, this one lists
	// whole profiles, so it needs the full catalog rather than just modules.
	allProfiles []catalog.Profile
	// imageDefs are the image definitions the image mode can run; with none,
	// that mode is not offered.
	imageDefs []domain.ImageDef
	// images checks that the picked definition can run (built or remote).
	images ImageService
	// overridingFlags are the flags that will override the answers after the
	// review (see GenerateService.OverridingFlags).
	overridingFlags []string
}

// loadImageDefs reads the user's image definitions; an unreadable directory
// just leaves the image mode out.
func loadImageDefs() []domain.ImageDef {
	defs, _ := domain.LoadImageDefs(domain.UserImageDir())
	return defs
}

func (w wizardContext) steps(s *State) []Step {
	steps := []Step{w.workspaceStep(), w.modeStep()}

	switch s.String(stepKeyMode) {
	case string(types.BuildModeProfiles):
		steps = append(steps, w.variantStep())
	case string(types.BuildModeImage):
		steps = append(steps, w.imageDefStep())
	case modeChoiceCustomFromProfile:
		// Only appears when the user explicitly chose to start from a profile
		// (built-in or their own); it pre-selects that profile's modules before
		// the per-category steps.
		if step, ok := w.profileStep(); ok {
			steps = append(steps, step)
		}
	}

	steps = append(steps, w.categorySteps(s)...)
	steps = append(steps, w.optionSteps(s)...)

	if !w.remoteImageDerived(s) && !w.contentNamedImage(s) && currentMode(s) != types.BuildModeImage {
		steps = append(steps, w.imageStep())
	}
	steps = append(steps, w.subnetStep())
	steps = append(steps, w.portsStep())
	steps = append(steps, w.volumesStep())
	if step, ok := w.sharedVolumesStep(s); ok {
		steps = append(steps, step)
	}
	steps = append(steps, w.skillSteps(s)...)
	steps = append(steps, w.envSteps(s)...)
	steps = append(steps, w.reviewStep())
	return steps
}

// reviewDescription is the review's help: nothing is written until it is
// confirmed, and any flags given on the command line still win.
func (w wizardContext) reviewDescription() string {
	description := "Nothing is written yet. Confirm to generate the devcontainer, or pick an answer to change it."
	if len(w.overridingFlags) == 0 {
		return description
	}
	flags := make([]string, len(w.overridingFlags))
	for i, f := range w.overridingFlags {
		flags[i] = "--" + f
	}
	return description + " The flags you passed (" + strings.Join(flags, ", ") + ") still override these answers."
}

// reviewStep closes the init wizard with the summary of every answer, where
// the user confirms, cancels or goes back to edit one of them.
func (w wizardContext) reviewStep() Step {
	return Step{Key: stepKeyReview, Build: func(*State) Field {
		return Field{
			Kind:        FieldReview,
			Section:     SectionReview,
			Title:       "Review your devcontainer",
			Description: w.reviewDescription(),
			Initial:     ReviewConfirm,
		}
	}}
}

// parsePortsCSV splits a comma-separated list of docker port specs, trimming
// blanks. Specs are stored verbatim; the generator binds those without an
// explicit host IP to 127.0.0.1.
func parsePortsCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (w wizardContext) portsStep() Step {
	return Step{Key: stepKeyPorts, Build: func(s *State) Field {
		initial := strings.Join(w.base.Compose.Ports, ",")
		if s.Has(stepKeyPorts) {
			initial = s.String(stepKeyPorts)
		}
		return Field{
			Kind:        FieldInput,
			Section:     SectionContainer,
			Title:       "Ports to publish",
			Description: "Comma-separated, e.g. 8080:80,5432:5432. Bound to 127.0.0.1 unless you give an IP (IP:HOST:CONTAINER). Empty for none.",
			Initial:     initial,
			Preview:     previewPorts,
			Validate: func(v string) error {
				return domain.ValidatePortSpecs(parsePortsCSV(v))
			},
		}
	}}
}

// previewPorts spells out each valid port spec of raw as it will be
// published; specs still being typed are left out.
func previewPorts(raw string) []string {
	var lines []string
	for _, spec := range parsePortsCSV(raw) {
		b, err := domain.ParsePortSpec(spec)
		if err != nil {
			continue
		}
		lines = append(lines, describePortBinding(b))
	}
	return lines
}

func describePortBinding(b domain.PortBinding) string {
	host := b.HostIP + ":" + b.HostPort
	if b.HostPort == "" {
		host = b.HostIP + ":<any free port>"
	}
	line := host + " (host) → " + b.ContainerPort + " (container)"
	if b.Protocol != "" {
		line += " " + b.Protocol
	}
	if !b.IsLoopback() {
		line += " · reachable from other machines"
	}
	return line
}

// previewVolumes spells out each valid volume spec of raw as it will be
// mounted; specs still being typed are left out.
func previewVolumes(raw string) []string {
	var lines []string
	for _, spec := range parseVolumesCSV(raw) {
		m, err := domain.ParseVolumeSpec(spec)
		if err != nil {
			continue
		}
		lines = append(lines, describeVolumeMount(m))
	}
	return lines
}

func describeVolumeMount(m domain.VolumeMount) string {
	var line string
	switch m.Kind {
	case domain.VolumeAnonymous:
		line = "anonymous volume → " + m.Target
	case domain.VolumeBind:
		line = "host path " + m.Source + " → " + m.Target
	default:
		line = "volume " + m.Source + " → " + m.Target
	}
	switch {
	case m.Mode == "ro":
		line += " (read-only)"
	case m.Mode != "":
		line += " (" + m.Mode + ")"
	}
	return line
}

// parseVolumesCSV splits a comma-separated list of docker volume specs,
// trimming blanks. Specs are stored verbatim and threaded into the devcontainer
// service by the generator.
func parseVolumesCSV(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (w wizardContext) volumesStep() Step {
	return Step{Key: stepKeyVolumes, Build: func(s *State) Field {
		volumes := w.base.Compose.Volumes
		if p, ok := w.pickedProfile(s); ok && s.String(stepKeyMode) == modeChoiceCustomFromProfile && len(p.Volumes) > 0 {
			volumes = p.Volumes
		}
		initial := strings.Join(volumes, ",")
		if s.Has(stepKeyVolumes) {
			initial = s.String(stepKeyVolumes)
		}
		return Field{
			Kind:        FieldInput,
			Section:     SectionContainer,
			Title:       "Extra volumes",
			Description: "Comma-separated SOURCE:TARGET[:MODE], or a bare /TARGET for an anonymous volume. SOURCE is a volume name or a path starting with ., /, ~ or $; MODE is ro, rw, z, Z, cached, delegated, consistent or nocopy. E.g. myvol:/data,./cache:/cache:ro. Empty for none.",
			Initial:     initial,
			Preview:     previewVolumes,
			Validate: func(v string) error {
				return domain.ValidateVolumeSpecs(parseVolumesCSV(v))
			},
		}
	}}
}

// sharedVolumeChoiceLabel leads with the id so a wizard choice maps straight
// onto --shared-volumes and 'volume' arguments.
func sharedVolumeChoiceLabel(sv types.SharedVolumeSpec) string {
	return fmt.Sprintf("%s — %s (%s)", sv.ID, sv.Label, sv.Category)
}

func sharedVolumeChoiceDescription(sv types.SharedVolumeSpec) string {
	targets := make([]string, len(sv.Entries))
	for i, e := range sv.Entries {
		targets[i] = "~/" + e.Target
	}
	return "Keeps " + strings.Join(targets, ", ") + " in the shared volume " + sv.ID + "."
}

// onlyAvailableSharedVolumes drops preselected ids the current modules no
// longer offer, so nothing stays selected without being shown.
func onlyAvailableSharedVolumes(ids []string, available []types.SharedVolumeSpec) []string {
	var out []string
	for _, id := range ids {
		if slices.ContainsFunc(available, func(sv types.SharedVolumeSpec) bool { return sv.ID == id }) {
			out = append(out, id)
		}
	}
	return out
}

func (w wizardContext) sharedVolumesStep(s *State) (Step, bool) {
	draft := w.reduce(s)
	available := domain.AvailableSharedVolumes(draft)
	if len(available) == 0 {
		return Step{}, false
	}
	return Step{Key: stepKeySharedVolumes, Build: func(st *State) Field {
		opts := make([]Option, len(available))
		for i, sv := range available {
			opts[i] = Option{Value: sv.ID, Label: sharedVolumeChoiceLabel(sv), Description: sharedVolumeChoiceDescription(sv)}
		}
		initial := onlyAvailableSharedVolumes(w.base.Compose.SharedVolumes, available)
		if p, ok := w.pickedProfile(st); ok && st.String(stepKeyMode) == modeChoiceCustomFromProfile && len(p.SharedVolumes) > 0 {
			initial = catalog.ResolveSharedVolumeIDs(p.SharedVolumes, available)
		}
		if st.Has(stepKeySharedVolumes) {
			initial = st.Strings(stepKeySharedVolumes)
		}
		return Field{
			Kind:        FieldMultiselect,
			Section:     SectionContainer,
			Title:       "Shared volumes",
			Description: "Caches and tool logins kept in volumes every one of your containers can mount, so they survive rebuilds and are shared across projects.",
			Choices:     opts,
			Initial:     initial,
		}
	}}, true
}

func (w wizardContext) workspaceStep() Step {
	return Step{Key: stepKeyWorkspace, Build: func(s *State) Field {
		initial := w.workspace
		if s.Has(stepKeyWorkspace) {
			initial = s.String(stepKeyWorkspace)
		}
		return Field{
			Kind:        FieldInput,
			Section:     SectionProject,
			Title:       "Workspace name",
			Description: "Prefixes this project's containers, network and volumes, so two projects never collide.",
			Initial:     initial,
			Validate: func(v string) error {
				if !domain.IsValidDockerName(v) {
					return fmt.Errorf("invalid Docker name (allowed: a-z A-Z 0-9 _ . -, ≤63 chars, start alphanumeric)")
				}
				return nil
			},
		}
	}}
}

// modeStep offers all 3 starting points up front (plain custom, custom from a
// profile, profiles/remote) rather than nesting the profile choice as an
// auto-appearing sub-step of custom — see modeChoiceCustomFromProfile.
func (w wizardContext) modeStep() Step {
	return Step{Key: stepKeyMode, Build: func(s *State) Field {
		modeChoiceOrder := []string{string(types.BuildModeCustom), modeChoiceCustomFromProfile, string(types.BuildModeProfiles)}
		if w.offersImageMode() {
			modeChoiceOrder = append(modeChoiceOrder, string(types.BuildModeImage))
		}
		choices := make([]Option, len(modeChoiceOrder))
		for i, m := range modeChoiceOrder {
			choices[i] = Option{Value: m, Label: modeChoiceLabels[m], Description: modeChoiceDescriptions[m]}
		}
		// An existing project only ever persisted a real BuildMode, never the
		// wizard-only "from a profile" choice, so re-entering the wizard starts
		// on the mode the project already uses.
		initial := string(w.base.Mode)
		if initial == "" {
			initial = string(types.BuildModeCustom)
		}
		if s.Has(stepKeyMode) {
			initial = s.String(stepKeyMode)
		}
		return Field{
			Kind:        FieldSelect,
			Section:     SectionProject,
			Title:       "Build mode",
			Description: "Where the container image comes from. It decides which of the next questions apply.",
			Choices:     choices,
			Initial:     initial,
		}
	}}
}

func (w wizardContext) variantStep() Step {
	return Step{Key: stepKeyVariant, Build: func(s *State) Field {
		initial := "nodejs"
		if w.base.Remote != nil && w.base.Remote.Variant != "" {
			initial = w.base.Remote.Variant
		}
		if s.Has(stepKeyVariant) {
			initial = s.String(stepKeyVariant)
		}
		return Field{
			Kind:        FieldSelect,
			Section:     SectionProject,
			Title:       "Profile",
			Description: "The pre-built image to pull. Its modules are baked into the image, so they cannot be changed here.",
			Choices:     ProfileChoices(domain.ProfileDirs()...),
			Initial:     initial,
		}
	}}
}

// profileStep lets the user start from any known profile — built-in or their
// own. It only appears when they explicitly picked the "custom, from a
// profile" mode choice (see steps()), never as an auto-appended extra
// question. Selecting one seeds the per-category module multiselects.
func (w wizardContext) profileStep() (Step, bool) {
	if len(w.allProfiles) == 0 {
		return Step{}, false
	}
	return Step{Key: stepKeyProfile, Build: func(s *State) Field {
		choices := []Option{{Value: "", Label: "(none — choose modules manually)", Description: "Start with nothing checked, as in plain custom mode."}}
		for _, p := range w.allProfiles {
			label := p.ID
			if len(p.Modules) > 0 {
				label = fmt.Sprintf("%s (%s)", p.ID, strings.Join(p.Modules, ", "))
			}
			choices = append(choices, Option{Value: p.ID, Label: label, Description: profileDescription(p)})
		}
		initial := ""
		if s.Has(stepKeyProfile) {
			initial = s.String(stepKeyProfile)
		}
		return Field{
			Kind:        FieldSelect,
			Section:     SectionProject,
			Title:       "Start from which profile?",
			Description: "Pre-checks the profile's modules, skills and volumes; every one can still be changed afterwards.",
			Choices:     choices,
			Initial:     initial,
		}
	}}, true
}

// profileDescription is the hover help of a profile: its own label, else the
// modules it bundles.
func profileDescription(p catalog.Profile) string {
	if p.Label != "" {
		return p.Label
	}
	if len(p.Modules) > 0 {
		return "Modules: " + strings.Join(p.Modules, ", ")
	}
	return "A profile with no modules."
}

func (w wizardContext) profileByID(id string) (catalog.Profile, bool) {
	for _, p := range w.allProfiles {
		if p.ID == id {
			return p, true
		}
	}
	return catalog.Profile{}, false
}

// pickedProfile is the profile chosen in profileStep, if any. Every step that
// comes after it seeds from it through this one accessor — modules, scripts,
// skills and skills mode alike — so "start from this profile" means the same
// thing for all of them instead of each step deciding for itself.
func (w wizardContext) pickedProfile(s *State) (catalog.Profile, bool) {
	pid := s.String(stepKeyProfile)
	if pid == "" {
		return catalog.Profile{}, false
	}
	return w.profileByID(pid)
}

// profileCategoryIDs returns the profile's module and service ids that belong
// to UI category c, so a profile's services are preselected like its modules.
func profileCategoryIDs(p catalog.Profile, c types.UICategory) []string {
	var ids []string
	for _, id := range p.Modules {
		if spec := catalog.GetDockerfileModule(types.ModuleID(id)); spec != nil && spec.UICategory == c {
			ids = append(ids, id)
		}
	}
	for _, svc := range p.Services {
		if spec := catalog.GetComposeService(svc.ID); spec != nil && spec.UICategory == c {
			ids = append(ids, string(svc.ID))
		}
	}
	return ids
}

func (w wizardContext) categorySteps(s *State) []Step {
	var steps []Step
	for _, c := range catalog.CategoriesInOrder() {
		if len(categoryChoices(c, currentMode(s), w.selectedModuleIDs(s))) == 0 {
			continue
		}
		category := c
		steps = append(steps, Step{Key: categoryStepKey(category), Build: func(s *State) Field {
			// Seed from base, or from the chosen profile's modules in this
			// category. An explicit answer for this category always wins.
			initial := baseCategoryIDs(w.base, category)
			if p, ok := w.pickedProfile(s); ok {
				initial = profileCategoryIDs(p, category)
			}
			if s.Has(categoryStepKey(category)) {
				initial = s.Strings(categoryStepKey(category))
			}

			// Pre-select any module in this category that is required by an
			// already selected module or service (e.g. codex-cli -> nodejs -> github-cli).
			reqs := requiredModulesForSelected(w.selectedEntryIDs(s))
			for _, reqID := range slices.Sorted(maps.Keys(reqs)) {
				if spec := catalog.GetDockerfileModule(reqID); spec != nil && spec.UICategory == category {
					if !slices.Contains(initial, string(reqID)) {
						initial = append(initial, string(reqID))
					}
				}
			}

			return categoryField(category, categoryChoices(category, currentMode(s), w.selectedModuleIDs(s)), initial)
		}})
	}
	return steps
}

func categoryField(category types.UICategory, choices []Option, initial []string) Field {
	return Field{
		Kind:        FieldMultiselect,
		Section:     SectionModules,
		Title:       types.UICategoryLabels[category],
		Description: "Check the ones you need, or nothing. Modules your other choices depend on come pre-checked.",
		Choices:     choices,
		Initial:     initial,
	}
}

func (w wizardContext) optionSteps(s *State) []Step {
	selected := w.selectedEntryIDs(s)
	localCached := currentMode(s) == types.BuildModeCustom
	var steps []Step
	for _, m := range catalog.DockerfileModules {
		// Always-on modules (e.g. base) never appear in the category multiselects,
		// so they are never "selected" there — but their own options (e.g. the
		// default Powerlevel10k style) must still be offered.
		if !localCached || (!selected[string(m.ID)] && !m.Always) {
			continue
		}
		steps = append(steps, w.entryOptionSteps(string(m.ID), m.Label, m.Options, moduleOptionsOf(w.base.Dockerfile.Modules, string(m.ID)))...)
	}
	for _, svc := range catalog.ComposeServices {
		if !selected[string(svc.ID)] {
			continue
		}
		steps = append(steps, w.entryOptionSteps(string(svc.ID), svc.Label, svc.Options, ServiceOptionsOf(w.base.Compose.Services, string(svc.ID)))...)
	}
	return steps
}

func (w wizardContext) entryOptionSteps(entryID, entryLabel string, options []types.ModuleOption, prevOpts map[string]any) []Step {
	var steps []Step
	for _, o := range options {
		option := o
		key := optionStepKey(entryID, option.ID)
		steps = append(steps, Step{Key: key, Build: func(s *State) Field {
			var initial any = optionDefault(option, prevOpts)
			if s.Has(key) {
				initial = optionAnswer(s, key, option)
			}
			return optionField(entryLabel, option, initial)
		}})
	}
	return steps
}

func (w wizardContext) remoteImageDerived(s *State) bool {
	return currentMode(s) == types.BuildModeProfiles && s.String(stepKeyVariant) != ""
}

// contentNamedImage reports whether the image tag is derived from the build's
// origin and content (every local custom build), so asking for a name would
// only offer a value that is then replaced.
func (w wizardContext) contentNamedImage(s *State) bool {
	return currentMode(s) == types.BuildModeCustom
}

// offersImageMode reports whether the image mode has something to run: a
// definition to pick, or the image an image-mode project already uses.
func (w wizardContext) offersImageMode() bool {
	return len(w.imageDefs) > 0 || w.base.Mode == types.BuildModeImage
}

// imageKeepCurrent is the picker value that keeps the project's current image.
// It cannot collide with a definition name, which never contains ':'.
const imageKeepCurrent = ":keep"

// currentImageUnmatched reports whether an image-mode project runs a reference
// that matches no definition (a registry image named directly).
func (w wizardContext) currentImageUnmatched() bool {
	if w.base.Mode != types.BuildModeImage || w.base.Image == "" {
		return false
	}
	return !slices.ContainsFunc(w.imageDefs, func(def domain.ImageDef) bool { return domain.ImageTag(def) == w.base.Image })
}

// imageDefStep picks the image definition an image-mode project runs. A build
// definition that was never built is refused here, with the command that
// builds it, rather than failing later when the container starts. A project
// whose image matches no definition is offered to keep it, first and
// preselected, so reopening the wizard never swaps it silently.
func (w wizardContext) imageDefStep() Step {
	return Step{Key: stepKeyImageDef, Build: func(s *State) Field {
		var choices []Option
		initial := ""
		if w.currentImageUnmatched() {
			choices = append(choices, Option{Value: imageKeepCurrent, Label: "keep " + w.base.Image, Description: "Keep running the image this project already uses."})
			initial = imageKeepCurrent
		}
		choices = append(choices, ImageDefChoices(w.imageDefs)...)
		for _, def := range w.imageDefs {
			if domain.ImageTag(def) == w.base.Image {
				initial = def.Name
			}
		}
		if s.Has(stepKeyImageDef) {
			initial = s.String(stepKeyImageDef)
		}
		return Field{
			Kind:        FieldSelect,
			Section:     SectionProject,
			Title:       "Image",
			Description: "The image definition to run. A build definition must have been built ('image build <name>') first.",
			Choices:     choices,
			Initial:     initial,
			Validate: func(name string) error {
				if name == imageKeepCurrent {
					return nil
				}
				_, err := w.images.Available(name)
				return err
			},
		}
	}}
}

// ImageDefChoices lists image definitions as picker options, labelled with
// their description when they have one.
func ImageDefChoices(defs []domain.ImageDef) []Option {
	choices := make([]Option, 0, len(defs))
	for _, def := range defs {
		label := def.Name
		if def.Label != "" {
			label = fmt.Sprintf("%s — %s", def.Name, def.Label)
		}
		choices = append(choices, Option{Value: def.Name, Label: label, Description: domain.ImageTag(def)})
	}
	return choices
}

// pickedImageRef is the reference of the image chosen in image mode.
func (w wizardContext) pickedImageRef(s *State) string {
	if s.String(stepKeyImageDef) == imageKeepCurrent {
		return w.base.Image
	}
	for _, def := range w.imageDefs {
		if def.Name == s.String(stepKeyImageDef) {
			return domain.ImageTag(def)
		}
	}
	return ""
}

func (w wizardContext) imageStep() Step {
	return Step{Key: stepKeyImage, Build: func(s *State) Field {
		initial := w.base.Image
		if s.Has(stepKeyImage) {
			initial = s.String(stepKeyImage)
		}
		return Field{
			Kind:        FieldInput,
			Section:     SectionContainer,
			Title:       "Image name",
			Description: "Docker image the project's container runs.",
			Initial:     initial,
			Validate: func(v string) error {
				if !domain.IsValidImageName(v) {
					return fmt.Errorf("invalid Docker image name")
				}
				return nil
			},
		}
	}}
}

func (w wizardContext) subnetStep() Step {
	return Step{Key: stepKeySubnet, Build: func(s *State) Field {
		initial := w.suggestedSubnet
		if s.Has(stepKeySubnet) {
			initial = s.String(stepKeySubnet)
		}
		return Field{
			Kind:        FieldInput,
			Section:     SectionContainer,
			Title:       "Network subnet (CIDR)",
			Description: "Private address range of the project's Docker network. The suggestion is free on this machine.",
			Initial:     initial,
			Validate: func(v string) error {
				if !domain.IsValidCidr(v) {
					return fmt.Errorf("invalid CIDR")
				}
				if clash := domain.SubnetConflict(v, w.usedSubnets); clash != nil {
					return fmt.Errorf("overlaps with existing network %s", domain.FormatCidr(*clash))
				}
				return nil
			},
		}
	}}
}

func (w wizardContext) envSteps(s *State) []Step {
	var steps []Step
	for _, e := range domain.CollectRequiredEnvVars(w.reduce(s)) {
		envVar := e
		steps = append(steps, Step{Key: envStepKey(envVar.Name), Build: func(s *State) Field {
			initial := w.base.Env[envVar.Name]
			if initial == "" {
				initial = envVar.Default
			}
			if s.Has(envStepKey(envVar.Name)) {
				initial = s.String(envStepKey(envVar.Name))
			}
			return Field{
				Kind:        FieldInput,
				Section:     SectionVariables,
				Title:       envVar.Prompt,
				Description: "Saved in the project's .env and passed into the container as " + envVar.Name + ". Empty keeps the current value, if any.",
				Initial:     initial,
			}
		}})
	}
	return steps
}

// reduce folds the gathered wizard answers into a DevcontainerConfig. It is
// called both mid-wizard (to discover required env vars from the current
// selection) and once at the end to produce the final config.
func (w wizardContext) reduce(s *State) *types.DevcontainerConfig {
	mode := currentMode(s)
	selected := w.selectedEntryIDs(s)

	var modules []types.SelectedModule
	if mode == types.BuildModeCustom {
		for _, m := range catalog.DockerfileModules {
			// Always-on modules are never part of the category selection (see
			// optionSteps), but their own answered options must still be saved.
			if !selected[string(m.ID)] && !m.Always {
				continue
			}
			modules = append(modules, types.SelectedModule{ID: m.ID, Options: w.entryOptions(s, string(m.ID), m.Options, moduleOptionsOf(w.base.Dockerfile.Modules, string(m.ID)))})
		}
	}

	var services []types.SelectedService
	for _, svc := range catalog.ComposeServices {
		if !selected[string(svc.ID)] {
			continue
		}
		services = append(services, types.SelectedService{ID: svc.ID, Options: w.entryOptions(s, string(svc.ID), svc.Options, ServiceOptionsOf(w.base.Compose.Services, string(svc.ID)))})
	}

	workspace := w.workspace
	if s.Has(stepKeyWorkspace) {
		workspace = s.String(stepKeyWorkspace)
	}

	env := map[string]string{}
	for k, v := range w.base.Env {
		env[k] = v
	}

	draft := &types.DevcontainerConfig{
		Mode:       mode,
		Image:      s.String(stepKeyImage),
		Workspace:  workspace,
		Dockerfile: types.DockerfileConfig{Modules: modules, Scripts: w.selectedScripts(s)},
		Skills:     w.selectedSkills(s),
		Compose:    types.ComposeConfig{Services: services, Subnet: s.String(stepKeySubnet)},
		Env:        env,
	}

	if s.String(stepKeyMode) == modeChoiceCustomFromProfile && s.Has(stepKeyProfile) {
		draft.Origin = s.String(stepKeyProfile)
	}
	if draft.Image == "" {
		draft.Image = w.base.Image
	}

	if s.Has(stepKeyPorts) {
		draft.Compose.Ports = parsePortsCSV(s.String(stepKeyPorts))
	} else {
		draft.Compose.Ports = w.base.Compose.Ports
	}

	if s.Has(stepKeyVolumes) {
		draft.Compose.Volumes = parseVolumesCSV(s.String(stepKeyVolumes))
	} else {
		draft.Compose.Volumes = w.base.Compose.Volumes
	}

	if s.Has(stepKeySharedVolumes) {
		draft.Compose.SharedVolumes = s.Strings(stepKeySharedVolumes)
	} else {
		draft.Compose.SharedVolumes = append([]string(nil), w.base.Compose.SharedVolumes...)
	}

	if s.String(stepKeyMode) == modeChoiceCustomFromProfile {
		if p, ok := w.pickedProfile(s); ok {
			// Services, volumes and shared volumes were seeded into their steps and may
			// have been changed there; the rest of the template applies as-is.
			// An invalid template was already reported by Configure.
			p.Services, p.Volumes, p.SharedVolumes = nil, nil, nil
			_ = domain.ApplyProfileTemplate(draft, p)
		}
	} else if mode == types.BuildModeCustom {
		// Re-running the wizard on a derived project keeps its base image.
		draft.Dockerfile.From = w.base.Dockerfile.From
	}

	if mode == types.BuildModeImage {
		if ref := w.pickedImageRef(s); ref != "" {
			draft.Image = ref
		}
	}

	if mode == types.BuildModeProfiles {
		variant := s.String(stepKeyVariant)
		registry := ""
		if w.base.Remote != nil {
			registry = w.base.Remote.Registry
		}
		if variant != "" {
			draft.Remote = &types.RemoteConfig{Variant: variant, Registry: registry}
			draft.Image = domain.ResolveRemoteImage(variant, domain.ResolveRegistry("", registry))
		}
	}

	if s.Has(stepKeySharedVolumes) {
		// Filtered against the finished draft, the same one the shared-volumes
		// step offers its choices from: an answer given before an edit dropped
		// its module keeps only the volumes still offered.
		draft.Compose.SharedVolumes = onlyAvailableSharedVolumes(draft.Compose.SharedVolumes, domain.AvailableSharedVolumes(draft))
	}

	for _, e := range domain.CollectRequiredEnvVars(draft) {
		if v := s.String(envStepKey(e.Name)); v != "" {
			env[e.Name] = v
		}
	}
	return draft
}

// selectedScripts are the custom scripts of the profile picked in the wizard,
// or the ones the project already carried when no profile was picked. Picking a
// profile replaces them rather than merging: the wizard's profile step is
// "start from this profile", so leaving the previous profile's scripts behind
// would quietly build an image neither profile describes.
//
// Profiles mode builds no image here, so it carries no scripts either.
func (w wizardContext) selectedScripts(s *State) []types.CustomScript {
	if currentMode(s) != types.BuildModeCustom {
		return nil
	}
	p, ok := w.pickedProfile(s)
	if !ok {
		return w.base.Dockerfile.Scripts
	}
	scripts, err := domain.ProfileScripts(p)
	if err != nil {
		// A broken profile must not silently drop the project's own scripts; the
		// generate flow validates and reports them right after.
		return w.base.Dockerfile.Scripts
	}
	return scripts
}

func (w wizardContext) entryOptions(s *State, entryID string, options []types.ModuleOption, prevOpts map[string]any) map[string]any {
	opts := map[string]any{}
	for _, o := range options {
		key := optionStepKey(entryID, o.ID)
		if s.Has(key) {
			opts[o.ID] = optionAnswer(s, key, o)
		} else {
			opts[o.ID] = optionDefault(o, prevOpts)
		}
	}
	return opts
}

// Configure runs the interactive wizard (via the Prompter) starting from base
// and returns the resolved config. cwd seeds the default workspace name and the
// subnet suggestion from the project location.
func (s GenerateService) Configure(base *types.DevcontainerConfig, cwd string, prompt Prompter) (*types.DevcontainerConfig, error) {
	workspace := base.Workspace
	if workspace == "" {
		workspace = domain.SanitizeDockerName(filepath.Base(cwd), "devcontainer")
	}

	usedSubnets := domain.ListUsedSubnets(captureFunc(), domain.WorkspaceNetworkNames(workspace)...)
	preferredSubnet := base.Compose.Subnet
	if preferredSubnet == "" {
		preferredSubnet = domain.DefaultSubnet
	}

	ctx := wizardContext{
		base:            base,
		workspace:       workspace,
		usedSubnets:     usedSubnets,
		suggestedSubnet: domain.FindFreeSubnet(preferredSubnet, usedSubnets),
		allProfiles:     catalog.All(domain.ProfileDirs()...),
		imageDefs:       loadImageDefs(),
		overridingFlags: s.OverridingFlags,
	}

	state, err := prompt.Wizard(ctx.steps)
	if err != nil {
		return nil, err
	}
	if err := ctx.profileTemplateError(state); err != nil {
		return nil, err
	}
	return ctx.reduce(state), nil
}

// profileTemplateError reports a picked profile whose template is invalid,
// which reduce (being total) would otherwise silently drop.
func (w wizardContext) profileTemplateError(s *State) error {
	if s.String(stepKeyMode) != modeChoiceCustomFromProfile {
		return nil
	}
	p, ok := w.pickedProfile(s)
	if !ok {
		return nil
	}
	return domain.ApplyProfileTemplate(&types.DevcontainerConfig{Mode: types.BuildModeCustom}, p)
}

// moduleChoices lists the selectable Dockerfile modules in a UI category,
// excluding compose services (a profile is a pure module bundle).
func moduleChoices(c types.UICategory) []Option {
	var out []Option
	for _, e := range catalog.SelectableByCategory()[c] {
		if e.IsService {
			continue
		}
		out = append(out, Option{Value: e.ID, Label: e.Label, Description: e.Description})
	}
	return out
}

// baseModuleIDs returns the ids of base's Dockerfile modules belonging to a UI
// category, used to pre-select them in the module-only wizard.
func baseModuleIDs(base *types.DevcontainerConfig, c types.UICategory) []string {
	var ids []string
	for _, m := range base.Dockerfile.Modules {
		if spec := catalog.GetDockerfileModule(m.ID); spec != nil && spec.UICategory == c {
			ids = append(ids, string(m.ID))
		}
	}
	return ids
}

// SelectModules runs a trimmed wizard that only offers the per-category module
// multiselects (no services, options, workspace, ports, volumes, …) and returns
// the chosen module ids in catalog order. It backs `profile create`, where
// a profile is just a reusable bundle of modules.
func (s GenerateService) SelectModules(base *types.DevcontainerConfig, prompt Prompter) ([]string, error) {
	build := func(*State) []Step {
		var steps []Step
		for _, c := range catalog.CategoriesInOrder() {
			choices := moduleChoices(c)
			if len(choices) == 0 {
				continue
			}
			category := c
			steps = append(steps, Step{Key: categoryStepKey(category), Build: func(st *State) Field {
				initial := baseModuleIDs(base, category)
				if st.Has(categoryStepKey(category)) {
					initial = st.Strings(categoryStepKey(category))
				}

				// Pre-select any module in this category required by already selected modules
				reqs := requiredModulesForSelected(selectedEntryIDs(st))
				for _, reqID := range slices.Sorted(maps.Keys(reqs)) {
					if spec := catalog.GetDockerfileModule(reqID); spec != nil && spec.UICategory == category {
						if !slices.Contains(initial, string(reqID)) {
							initial = append(initial, string(reqID))
						}
					}
				}

				return categoryField(category, choices, initial)
			}})
		}
		return steps
	}

	state, err := prompt.Wizard(build)
	if err != nil {
		return nil, err
	}

	selected := selectedModuleIDs(state)
	var ids []string
	for _, m := range catalog.DockerfileModules {
		if selected[string(m.ID)] {
			ids = append(ids, string(m.ID))
		}
	}
	return ids, nil
}

// ProfileChoices lists the profiles usable for --profile under the "profiles"
// build mode: those with Profile.Remote set, i.e. a published
// ghcr.io/devcontainer-<id> image built by CI. A profile without one (e.g.
// a user profile) can still be applied locally via --profile in mode=custom, but
// is left out here — offering it would just fail the pull.
func ProfileChoices(dirs ...string) []Option {
	var choices []Option
	for _, p := range catalog.All(dirs...) {
		if !p.Remote {
			continue
		}
		label := p.ID
		if p.Label != "" {
			label = fmt.Sprintf("%s — %s", p.ID, p.Label)
		}
		choices = append(choices, Option{Value: p.ID, Label: label, Description: profileDescription(p)})
	}
	return choices
}

// skillSteps let the project pick agent skills and how they get installed. A
// yes/no gate comes first, and past it they are asked one category at a time in
// pages of skillsPerPage: the catalogue runs to dozens of entries, and one
// multiselect that long is unreadable. The
// mode step only appears once a skill is selected, since it has nothing to
// govern otherwise. Profiles mode is skipped: the installer and its alias come
// from a Dockerfile module, and a prebuilt image was not built with it.
func (w wizardContext) skillSteps(s *State) []Step {
	groups := catalog.AgentSkillsByCategory(domain.SkillDirs()...)
	if currentMode(s) != types.BuildModeCustom || len(groups) == 0 {
		return nil
	}
	// One yes/no before any listing: a project that wants no skills answers it
	// once instead of paging through every category to select nothing.
	steps := []Step{w.skillsEnabledStep()}
	if !s.Bool(stepKeySkillsEnabled) {
		return steps
	}
	for _, group := range groups {
		steps = append(steps, w.skillCategorySteps(s, group)...)
	}
	if len(pickedSkillIDs(s)) > 0 {
		steps = append(steps, w.skillsModeStep())
	}
	return steps
}

func (w wizardContext) skillsEnabledStep() Step {
	return Step{Key: stepKeySkillsEnabled, Build: func(s *State) Field {
		initial := len(w.initialSkillIDs(s)) > 0
		if s.Has(stepKeySkillsEnabled) {
			initial = s.Bool(stepKeySkillsEnabled)
		}
		return Field{
			Kind:        FieldConfirm,
			Section:     SectionSkills,
			Title:       "Add agent skills?",
			Description: "Skills are instructions that teach coding agents a task. They install into the project workspace, never globally.",
			Initial:     initial,
		}
	}}
}

// skillCategorySteps is one step per page of a category. Answering the skip
// sentinel drops the pages after it: the sentinel means the whole category, so
// there is nothing left to ask about it.
func (w wizardContext) skillCategorySteps(s *State, group catalog.SkillGroup) []Step {
	var steps []Step
	for page, key := range skillStepKeys(group) {
		steps = append(steps, Step{Key: key, Build: w.skillPageField(group, page)})
		if slices.Contains(s.Strings(key), skipSkillCategory) {
			break
		}
	}
	return steps
}

func (w wizardContext) skillPageField(group catalog.SkillGroup, page int) func(*State) Field {
	from := page * skillsPerPage
	to := min(from+skillsPerPage, len(group.Skills))
	return func(s *State) Field {
		choices := []Option{{Value: skipSkillCategory, Label: "Skip this category — install none of its skills", Description: "Drops every page of this category, including skills checked on earlier pages."}}
		pageIDs := make([]string, 0, to-from)
		for _, spec := range group.Skills[from:to] {
			choices = append(choices, Option{Value: string(spec.ID), Label: spec.Label, Description: spec.Description})
			pageIDs = append(pageIDs, string(spec.ID))
		}
		initial := intersectStrings(pageIDs, w.initialSkillIDs(s))
		if key := skillStepKey(group.ID, page); s.Has(key) {
			initial = s.Strings(key)
		}
		return Field{
			Kind:        FieldMultiselect,
			Section:     SectionSkills,
			Title:       skillPageTitle(group, from, to),
			Description: "Check the skills agents should know, or skip the category.",
			Choices:     choices,
			Initial:     initial,
		}
	}
}

func skillPageTitle(group catalog.SkillGroup, from, to int) string {
	if len(group.Skills) <= skillsPerPage {
		return group.Label
	}
	return fmt.Sprintf("%s — %d-%d of %d", group.Label, from+1, to, len(group.Skills))
}

func skillStepKeys(group catalog.SkillGroup) []string {
	pages := (len(group.Skills) + skillsPerPage - 1) / skillsPerPage
	keys := make([]string, 0, pages)
	for page := 0; page < pages; page++ {
		keys = append(keys, skillStepKey(group.ID, page))
	}
	return keys
}

// initialSkillIDs is what the pages arrive pre-checked with: the chosen
// profile's own skills, or the project's existing ones. A profile that declares
// skills means them the same way it means its modules, so they are not
// something to re-pick by hand.
func (w wizardContext) initialSkillIDs(s *State) []string {
	if p, ok := w.pickedProfile(s); ok {
		return skillIDStrings(p.Skills)
	}
	return skillIDStrings(w.base.Skills.Skills)
}

func intersectStrings(ids, want []string) []string {
	var out []string
	for _, id := range ids {
		if slices.Contains(want, id) {
			out = append(out, id)
		}
	}
	return out
}

// pickedSkillIDs is every skill the category pages selected. A category whose
// pages carry the skip sentinel contributes nothing, including what earlier
// pages of it had selected before the user went back and skipped it.
func pickedSkillIDs(s *State) []string {
	var out []string
	for _, group := range catalog.AgentSkillsByCategory(domain.SkillDirs()...) {
		out = append(out, categorySkillIDs(s, group)...)
	}
	return out
}

func categorySkillIDs(s *State, group catalog.SkillGroup) []string {
	var out []string
	for _, key := range skillStepKeys(group) {
		answered := s.Strings(key)
		if slices.Contains(answered, skipSkillCategory) {
			return nil
		}
		out = append(out, answered...)
	}
	return out
}

func (w wizardContext) skillsModeStep() Step {
	return Step{Key: stepKeySkillsMode, Build: func(s *State) Field {
		choices := []Option{
			{Value: string(types.SkillModeAuto), Label: "auto — install them on every container start", Description: "The container runs the installer each time it starts; nothing to remember."},
			{Value: string(types.SkillModeManual), Label: "manual — leave the install_skills command for you", Description: "Nothing runs on start; run install_skills inside the container when you want them."},
		}
		initial := string(w.base.Skills.ResolvedMode())
		// A profile that pinned a mode carries it too — its skills and the way
		// they install are one decision, not two.
		if p, ok := w.pickedProfile(s); ok && p.SkillsMode != "" {
			initial = string(p.SkillsMode)
		}
		if s.Has(stepKeySkillsMode) {
			initial = s.String(stepKeySkillsMode)
		}
		return Field{
			Kind:        FieldSelect,
			Section:     SectionSkills,
			Title:       "When should the skills install?",
			Description: "Decides whether the container installs the checked skills by itself or waits for you.",
			Choices:     choices,
			Initial:     initial,
		}
	}}
}

func (w wizardContext) selectedSkills(s *State) types.SkillsConfig {
	if currentMode(s) != types.BuildModeCustom {
		return types.SkillsConfig{}
	}
	// The skills steps normally always run in custom mode; when they did not,
	// fall back the same way selectedScripts does — to the chosen profile's
	// own skills, or the project's existing ones.
	if !s.Has(stepKeySkillsEnabled) {
		if p, ok := w.pickedProfile(s); ok {
			return types.SkillsConfig{Mode: p.SkillsMode, Skills: p.Skills}
		}
		return w.base.Skills
	}
	// Answering the gate with "no" is an answer, not a missing one: it clears
	// what the project or the profile brought rather than falling back to it.
	if !s.Bool(stepKeySkillsEnabled) {
		return types.SkillsConfig{}
	}
	picked := pickedSkillIDs(s)
	if len(picked) == 0 {
		return types.SkillsConfig{}
	}
	selected := make([]types.SkillID, 0, len(picked))
	for _, id := range picked {
		selected = append(selected, types.SkillID(id))
	}
	mode := w.base.Skills.Mode
	if p, ok := w.pickedProfile(s); ok && p.SkillsMode != "" {
		mode = p.SkillsMode
	}
	if s.Has(stepKeySkillsMode) {
		mode = types.SkillMode(s.String(stepKeySkillsMode))
	}
	return types.SkillsConfig{Mode: mode, Skills: selected}
}

func skillIDStrings(ids []types.SkillID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}

// SelectSkills runs a skills-only wizard: which agent skills a profile carries
// and how a project using it installs them. It backs `profile create`,
// where skills are part of the bundle just like modules.
func (s GenerateService) SelectSkills(base types.SkillsConfig, prompt Prompter) (types.SkillsConfig, error) {
	if len(catalog.AllAgentSkills(domain.SkillDirs()...)) == 0 {
		return types.SkillsConfig{}, nil
	}

	ctx := wizardContext{base: &types.DevcontainerConfig{Skills: base}}
	state, err := prompt.Wizard(ctx.skillSteps)
	if err != nil {
		return types.SkillsConfig{}, err
	}
	return ctx.selectedSkills(state), nil
}
