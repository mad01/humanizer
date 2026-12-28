package rules

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Profile names the kind of text a run checks. What the name selects depends
// on its ProfileKind.
type Profile string

const (
	// ProfileProcedure is for instructions: task briefs, steps, checklists.
	ProfileProcedure Profile = "procedure"
	// ProfileDescription is for descriptive text: status reports, summaries.
	ProfileDescription Profile = "description"
	// ProfileMessage is for a chat message or a comment.
	ProfileMessage Profile = "message"
	// ProfileBlog is for a blog post.
	ProfileBlog Profile = "blog"
	// ProfileDoc is for documentation.
	ProfileDoc Profile = "doc"
	// ProfilePR is for a pull request description.
	ProfilePR Profile = "pr"
)

// ProfileKind says what a profile changes about a run. The kinds share the
// profile flag and JSON field, but run different styles.
type ProfileKind string

const (
	// KindSTE profiles run the STE style instead of the Humanizer pack: the
	// rules whose humanizer-profile header names the profile, plus a repo's
	// glossary. The STE style holds rules shaped on Simplified Technical
	// English (ASD-STE100) for messages one agent writes for another.
	KindSTE ProfileKind = "STE"
	// KindText profiles run the Humanizer pack, every rule, with length caps
	// for one type of text. They take no glossary.
	KindText ProfileKind = "text-type"
)

// ProfileSpec is what a profile stands for. The numbers a text-type profile
// sets live here and nowhere else.
type ProfileSpec struct {
	Name Profile
	Kind ProfileKind
	// Use says in a few words which texts the profile is for.
	Use string
	// Caps are the length caps of a text-type profile. An STE profile has
	// none: its limits are rules of the STE style.
	Caps LengthCaps
	// Whole are the limits a text-type profile sets on the text as a whole.
	Whole WholeTextLimits
}

// LengthCaps are the most words a text-type profile allows. Zero leaves the
// rule at the max in its own YAML file.
type LengthCaps struct {
	SentenceWords  int
	ParagraphWords int
}

// WholeTextLimits are limits on properties that no single sentence shows, so
// a vale rule cannot check them: the statistical detector in internal/voice
// does. The zero value of a field switches its check off.
type WholeTextLimits struct {
	// SentenceMean is the highest mean sentence length, in words.
	SentenceMean int
	// SentenceP90 is the highest 90th percentile of sentence length, in words.
	SentenceP90 int
	// HeadingsPer1000 is the most headings of level 2 and deeper per 1000
	// prose words.
	HeadingsPer1000 int
	// NoQuestionHeadings flags a heading phrased as a question.
	NoQuestionHeadings bool
	// ShortEnding is the longest last sentence of a section, in words, that
	// still counts as a short ending.
	ShortEnding int
	// Words is the word budget: the most words in the text, list lines,
	// headings, table cells and blockquotes included.
	Words int
	// NoMarkup flags headings and bold text.
	NoMarkup bool
}

// profileSpecs is every profile there is.
var profileSpecs = []ProfileSpec{
	{Name: ProfileProcedure, Kind: KindSTE, Use: "task briefs and steps for an agent"},
	{Name: ProfileDescription, Kind: KindSTE, Use: "status reports and summaries for an agent"},
	{
		Name:  ProfileMessage,
		Kind:  KindText,
		Use:   "chat messages and comments",
		Caps:  LengthCaps{SentenceWords: 25, ParagraphWords: 70},
		Whole: WholeTextLimits{Words: 120, NoMarkup: true},
	},
	{
		Name: ProfileBlog,
		Kind: KindText,
		Use:  "blog posts",
		Caps: LengthCaps{SentenceWords: 30, ParagraphWords: 150},
		Whole: WholeTextLimits{
			SentenceMean:       18,
			SentenceP90:        32,
			HeadingsPer1000:    3,
			NoQuestionHeadings: true,
			ShortEnding:        6,
		},
	},
	{
		Name: ProfileDoc,
		Kind: KindText,
		Use:  "READMEs, guides and design docs",
		Caps: LengthCaps{SentenceWords: 30, ParagraphWords: 150},
	},
	{
		Name: ProfilePR,
		Kind: KindText,
		Use:  "pull request descriptions",
		Caps: LengthCaps{SentenceWords: 25, ParagraphWords: 70},
	},
}

// Profiles returns the profiles of the given kinds, or every profile when no
// kind is given.
func Profiles(kinds ...ProfileKind) []ProfileSpec {
	var out []ProfileSpec
	for _, s := range profileSpecs {
		if len(kinds) == 0 || slices.Contains(kinds, s.Kind) {
			out = append(out, s)
		}
	}
	return out
}

// ProfileNames lists the names of the profiles Profiles(kinds...) returns, in
// the form a message reads: "procedure or description".
func ProfileNames(kinds ...ProfileKind) string {
	var names []string
	for _, s := range Profiles(kinds...) {
		names = append(names, string(s.Name))
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// Spec returns what p stands for, or false for a name that is no profile.
func (p Profile) Spec() (ProfileSpec, bool) {
	for _, s := range profileSpecs {
		if s.Name == p {
			return s, true
		}
	}
	return ProfileSpec{}, false
}

// ParseProfile validates a profile name from a CLI flag or an MCP field. With
// kinds, a profile of another kind is an error that names the command to use.
func ParseProfile(s string, kinds ...ProfileKind) (Profile, error) {
	spec, ok := Profile(strings.ToLower(strings.TrimSpace(s))).Spec()
	if !ok {
		return "", fmt.Errorf("rules: unknown profile %q (want %s)", s, ProfileNames(kinds...))
	}
	if len(kinds) > 0 && !slices.Contains(kinds, spec.Kind) {
		if spec.Kind == KindSTE {
			return "", fmt.Errorf(
				"rules: %s is an STE profile: run `humanizer ste --profile %[1]s`", spec.Name)
		}
		return "", fmt.Errorf(
			"rules: %s is a text-type profile: run `humanizer detect --profile %[1]s`", spec.Name)
	}
	return spec.Name, nil
}

// StatisticalProfile resolves the profile name and the word budget of a
// statistical run. An empty name is a run without a profile, which gets the
// zero spec. A nil maxWords keeps the budget of the profile.
func StatisticalProfile(name string, maxWords *int) (ProfileSpec, error) {
	var spec ProfileSpec
	if name != "" {
		p, err := ParseProfile(name, KindText)
		if err != nil {
			return ProfileSpec{}, err
		}
		spec, _ = p.Spec()
	}
	if maxWords == nil {
		return spec, nil
	}
	if spec.Whole.Words == 0 {
		return ProfileSpec{}, needsWordBudget(spec.Name)
	}
	if *maxWords < 1 {
		return ProfileSpec{}, fmt.Errorf("rules: a word budget is at least 1, got %d", *maxWords)
	}
	spec.Whole.Words = *maxWords
	return spec, nil
}

// needsWordBudget is the error for a word budget passed with a profile that
// has none.
func needsWordBudget(profile Profile) error {
	var names []string
	for _, s := range profileSpecs {
		if s.Whole.Words > 0 {
			names = append(names, string(s.Name))
		}
	}
	want := strings.Join(names, " or ")
	if profile == "" {
		return fmt.Errorf("rules: a word budget needs profile %s", want)
	}
	return fmt.Errorf("rules: a word budget needs profile %s, not %s", want, profile)
}

// needsSTE is the error for an input only a run of an STE profile can use.
func needsSTE(what string, profile Profile) error {
	if profile == "" {
		return fmt.Errorf("rules: %s runs only with a profile (%s)", what, ProfileNames(KindSTE))
	}
	return fmt.Errorf(
		"rules: %s runs only with a profile of the STE style (%s), not with %s",
		what, ProfileNames(KindSTE), profile,
	)
}

// steRuleIDs returns the IDs of the rules that the STE profile p runs.
func steRuleIDs(p Profile) []string {
	var ids []string
	for _, r := range All() {
		if slices.Contains(r.Profiles, string(p)) {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// Describe says what s is for and which caps or rules it runs with.
func (s ProfileSpec) Describe() string {
	if s.Kind == KindSTE {
		return s.Use + ": the STE rules"
	}
	return fmt.Sprintf("%s: at most %d words in a sentence and %d in a paragraph",
		s.Use, s.Caps.SentenceWords, s.Caps.ParagraphWords)
}

// Describe lists the limits that are set, or "none".
func (l WholeTextLimits) Describe() string {
	var out []string
	number := func(limit int, format string) {
		if limit > 0 {
			out = append(out, fmt.Sprintf(format, limit))
		}
	}
	flag := func(on bool, text string) {
		if on {
			out = append(out, text)
		}
	}
	number(l.Words, "at most %d words")
	number(l.SentenceMean, "mean sentence length at most %d words")
	number(l.SentenceP90, "nine in ten sentences at most %d words")
	number(l.HeadingsPer1000, "at most %d headings per 1000 words")
	flag(l.NoQuestionHeadings, "no question headings")
	number(l.ShortEnding, "no section ending of %d words or fewer")
	flag(l.NoMarkup, "no headings or bold")
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

// ruleFilter resolves the rule IDs a run reports. With an STE profile it is
// the profile's rules, narrowed to the caller's list. Otherwise it is the
// caller's list, which must not name an STE rule: the Humanizer configs never
// load the STE style, so the filter would pass silently with no findings.
func ruleFilter(profile Profile, requested []string) ([]string, error) {
	spec, ok := profile.Spec()
	if profile != "" && !ok {
		return nil, fmt.Errorf("rules: unknown profile %q", profile)
	}
	if spec.Kind != KindSTE {
		if i := slices.IndexFunc(requested, isSTERule); i >= 0 {
			return nil, needsSTE(requested[i], profile)
		}
		return requested, nil
	}
	inProfile := steRuleIDs(profile)
	if len(requested) == 0 {
		return inProfile, nil
	}
	for _, id := range requested {
		if !slices.Contains(inProfile, id) {
			return nil, fmt.Errorf("rules: %s is not in the %s profile", id, profile)
		}
	}
	return requested, nil
}

// ruleCap is the max a text-type profile gives one length rule.
type ruleCap struct {
	ruleID string
	words  int
}

// ruleCaps pairs each cap that is set with the Humanizer rule it applies to.
func (c LengthCaps) ruleCaps() []ruleCap {
	caps := []ruleCap{
		{ruleID: "Humanizer.SentenceLength", words: c.SentenceWords},
		{ruleID: "Humanizer.ParagraphLength", words: c.ParagraphWords},
	}
	return slices.DeleteFunc(caps, func(rc ruleCap) bool { return rc.words == 0 })
}

// capNote is what the message of ruleID gets under s, so a finding says which
// cap it broke and not only the count. It is empty for a rule s does not cap.
func (s ProfileSpec) capNote(ruleID string) string {
	for _, rc := range s.Caps.ruleCaps() {
		if rc.ruleID == ruleID {
			return fmt.Sprintf(" The %s profile allows %d.", s.Name, rc.words)
		}
	}
	return ""
}

// valeIniName is the vale config at the root of the extracted pack.
const valeIniName = ".vale.ini"

// textValeIni renders the vale config of a text-type profile: the pack's own
// config, so the run matches one without a profile, plus a max for each rule
// the profile caps. vale merges a repeated section into the first.
func textValeIni(spec ProfileSpec) ([]byte, error) {
	base, err := valeFS.ReadFile(path.Join(packRoot, valeIniName))
	if err != nil {
		return nil, fmt.Errorf("read embedded %s: %w", valeIniName, err)
	}
	var b bytes.Buffer
	b.Write(base)
	fmt.Fprintf(&b, "\n# The caps of the %s profile, written by humanizer.\n[%s]\n",
		spec.Name, proseGlob)
	for _, rc := range spec.Caps.ruleCaps() {
		fmt.Fprintf(&b, "%s[max] = %d\n", rc.ruleID, rc.words)
	}
	return b.Bytes(), nil
}

// ensureTextConfig writes the vale config of a text-type profile and returns
// its path. The file sits beside the config of the pack extracted to
// cacheDir and uses the same styles folder, under a name no other run reads.
// The write is atomic and skipped when the file is unchanged, so concurrent
// runs need no lock.
func ensureTextConfig(cacheDir string, spec ProfileSpec) (string, error) {
	ini, err := textValeIni(spec)
	if err != nil {
		return "", err
	}
	cfg := filepath.Join(cacheDir, ".vale."+string(spec.Name)+".ini")
	if err := writeFileIfChanged(cfg, ini); err != nil {
		return "", err
	}
	return cfg, nil
}
