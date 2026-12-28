package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mad01/humanizer/internal/glossary"
	"github.com/mad01/humanizer/internal/rules"
)

type detectInput struct {
	Text        string   `json:"text"                   jsonschema:"the text to scan for AI-writing patterns"`
	Rules       []string `json:"rules,omitempty"        jsonschema:"restrict detection to these rule IDs (e.g. Humanizer.AIVocabulary); empty = all; use humanizer_rules_list to discover IDs"`
	MinSeverity string   `json:"min_severity,omitempty" jsonschema:"filter findings below this severity: suggestion, warning, or error (default suggestion)"`
	Profile     string   `json:"profile,omitempty"      jsonschema:"experimental: the kind of text. message, blog, doc or pr runs the Humanizer pack with length caps for that type of text. procedure (task briefs, steps) or description (status reports, summaries) runs the STE-lite rules instead of the pack. Empty runs the pack with its own caps"`
	Repo        string   `json:"repo,omitempty"         jsonschema:"experimental: absolute repo path whose CONTEXT.md glossaries become STE.Glossary substitutions at suggestion level; needs profile procedure or description"`
	Path        string   `json:"path,omitempty"         jsonschema:"experimental: file or directory the text belongs to, absolute or relative to repo; only the CONTEXT.md glossaries on its path apply, since a CONTEXT.md governs its own directory and everything below it; empty applies every glossary in the repo; needs repo"`
}

type detectFileInput struct {
	Path        string   `json:"path"                   jsonschema:"absolute path to a file to lint"`
	Rules       []string `json:"rules,omitempty"        jsonschema:"restrict detection to these rule IDs; empty = all"`
	MinSeverity string   `json:"min_severity,omitempty" jsonschema:"filter findings below this severity: suggestion, warning, or error"`
	Profile     string   `json:"profile,omitempty"      jsonschema:"experimental: the kind of text, with the same names as the profile of humanizer_detect: message, blog, doc or pr for length caps, procedure or description for the STE-lite rules; empty runs the Humanizer pack with its own caps"`
}

type detectFinding struct {
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name,omitempty"`
	Category string `json:"category,omitempty"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Match    string `json:"match,omitempty"`
	Message  string `json:"message"`
	Link     string `json:"link,omitempty"`
}

type detectOutput struct {
	Findings []detectFinding `json:"findings"`
	Summary  rules.Summary   `json:"summary"`
	Engine   string          `json:"engine"`
	Profile  rules.Profile   `json:"profile,omitempty" jsonschema:"the profile that ran; absent for a run without one"`
	Notes    []string        `json:"notes,omitempty" jsonschema:"warnings about the run, such as glossary synonyms skipped because the rule cannot match them, a rule vale skipped because it ran out of time, or a file type the rules do not check"`
}

func registerDetectTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_detect",
		Description: "Scan a block of text for AI-writing patterns from Wikipedia's \"Signs of AI writing\" (smart quotes, filler phrases, sycophancy, signposting, bold overuse, AI vocabulary, promotional language, copula avoidance, and more). Also flags em-dashes as a house style rule. " +
			"Backed by the vale CLI running an embedded Humanizer style pack. " +
			"Returns findings with rule_id (e.g. Humanizer.AIVocabulary), severity (suggestion|warning|error), line, column, matched text, and message. " +
			"Use before rewriting AI-heavy text so the rewrite targets are concrete. " +
			"Filter with rules=[...] to check specific patterns, or min_severity=error for only the highest-confidence tells. " +
			"To check one type of text (experimental), pass its profile: " + textProfileUses() + ". The pack runs with those caps and every other rule unchanged. Pass the same profile to humanizer_detect_statistical for its limits on the text as a whole. " +
			"To check a message one agent writes for another (experimental), pass profile=procedure (task briefs, steps) or profile=description (status reports): that runs the STE-lite rules (STE.* IDs, shaped on Simplified Technical English) instead of the Humanizer pack. " +
			"Add repo=<absolute path> to flag the synonyms the repo's CONTEXT.md glossaries ban, and path=<file or directory> to apply only the glossaries that govern that location.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(false),
			ReadOnlyHint:  true,
		},
	}, handleDetect)

	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_detect_file",
		Description: "Scan a file on disk for AI-writing patterns. Use instead of humanizer_detect when the text is already in a file: saves a read and lets vale use the real extension for format detection. " +
			"Takes an absolute path. Under the MCP sandbox only prose files (.md/.markdown/.txt) and Go sources (.go) beneath the allowRead roots in the sandbox settings (~/.config/srt/humanizer.json), plus /tmp paths, are readable; this tool still only makes sense on prose, so use humanizer_scan_go for Go source. A file that is not .md, .markdown or .txt gets no findings and a note that the rules did not run on it. " +
			"For anything else pass the text via humanizer_detect. Takes the same profile names as humanizer_detect (experimental), without the repo glossary. Returns the same findings shape as humanizer_detect.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(false),
			ReadOnlyHint:  true,
		},
	}, handleDetectFile)
}

// textProfileUses lists the text-type profiles for a tool description.
func textProfileUses() string {
	var uses []string
	for _, p := range rules.Profiles(rules.KindText) {
		uses = append(uses, fmt.Sprintf("%s (%s)", p.Name, p.Describe()))
	}
	return strings.Join(uses, ", ")
}

func handleDetect(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in detectInput,
) (*mcp.CallToolResult, detectOutput, error) {
	if strings.TrimSpace(in.Text) == "" {
		return nil, detectOutput{}, fmt.Errorf("humanizer_detect: text is required")
	}
	opts, notes, err := detectOptions(in)
	if err != nil {
		return nil, detectOutput{}, fmt.Errorf("humanizer_detect: %w", err)
	}
	findings, valeNotes, err := rules.Detect(ctx, in.Text, opts)
	if err != nil {
		return nil, detectOutput{}, fmt.Errorf("humanizer_detect: %w", err)
	}
	out := buildDetectOutput(findings, append(notes, valeNotes...))
	out.Profile = opts.Profile
	return nil, out, nil
}

// detectOptions validates the humanizer_detect input and resolves it into
// detect options, generating the repo glossary for path when repo is set.
// The notes are the glossary's warnings for the caller to see.
func detectOptions(in detectInput) (rules.DetectOptions, []string, error) {
	for _, id := range in.Rules {
		if _, ok := rules.Get(id); !ok {
			return rules.DetectOptions{}, nil, fmt.Errorf(
				"unknown rule %q (use humanizer_rules_list to see valid IDs)",
				id,
			)
		}
	}
	profile, err := parseProfile(in.Profile)
	if err != nil {
		return rules.DetectOptions{}, nil, err
	}
	if err := checkGlossaryFields(profile, in); err != nil {
		return rules.DetectOptions{}, nil, err
	}
	opts := rules.DetectOptions{Rules: in.Rules, MinSeverity: in.MinSeverity, Profile: profile}
	if in.Repo == "" {
		return opts, nil, nil
	}
	if !filepath.IsAbs(in.Repo) {
		return rules.DetectOptions{}, nil, fmt.Errorf(
			"repo must be an absolute path, got %q",
			in.Repo,
		)
	}
	repo, err := glossary.Load(in.Repo)
	if err != nil {
		return rules.DetectOptions{}, nil, repoGlossaryError(err, in.Repo, steCLIForm(profile, in))
	}
	opts.Glossary = repo.Rule(repo.Target(in.Path))
	return opts, repo.Warnings(), nil
}

// parseProfile resolves the optional profile field of a detect tool, which
// takes a profile of either kind.
func parseProfile(name string) (rules.Profile, error) {
	if name == "" {
		return "", nil
	}
	return rules.ParseProfile(name)
}

// checkGlossaryFields rejects a repo or path that would have no effect: only
// an STE profile runs the glossary, and path only narrows repo.
func checkGlossaryFields(profile rules.Profile, in detectInput) error {
	if in.Repo == "" && in.Path == "" {
		return nil
	}
	ste := rules.ProfileNames(rules.KindSTE)
	if spec, ok := profile.Spec(); ok && spec.Kind != rules.KindSTE {
		return fmt.Errorf("repo and path need profile %s: %s runs no glossary", ste, profile)
	}
	if in.Repo == "" {
		return errors.New("path needs repo")
	}
	if profile == "" {
		return fmt.Errorf("repo needs profile (%s)", ste)
	}
	return nil
}

func handleDetectFile(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in detectFileInput,
) (*mcp.CallToolResult, detectOutput, error) {
	if strings.TrimSpace(in.Path) == "" {
		return nil, detectOutput{}, fmt.Errorf("humanizer_detect_file: path is required")
	}
	for _, id := range in.Rules {
		if _, ok := rules.Get(id); !ok {
			return nil, detectOutput{}, fmt.Errorf("humanizer_detect_file: unknown rule %q", id)
		}
	}
	profile, err := parseProfile(in.Profile)
	if err != nil {
		return nil, detectOutput{}, fmt.Errorf("humanizer_detect_file: %w", err)
	}
	findings, notes, err := rules.DetectFile(ctx, in.Path, rules.DetectOptions{
		Rules:       in.Rules,
		MinSeverity: in.MinSeverity,
		Profile:     profile,
	})
	if err != nil {
		return nil, detectOutput{}, fmt.Errorf(
			"humanizer_detect_file: %w",
			detectFileError(err, in.Path),
		)
	}
	out := buildDetectOutput(findings, notes)
	out.Profile = profile
	return nil, out, nil
}

// detectFileError turns a sandbox permission denial into a structured error
// whose use_instead field names humanizer_detect (thismoon ADR-0028). Outside
// the readable roots a denied path's siblings are denied too, so the hint
// says to switch tools, not retry with the next file from the same
// directory.
func detectFileError(err error, path string) error {
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	redirect, _ := json.Marshal(struct {
		Error      string `json:"error"`
		UseInstead string `json:"use_instead"`
		Hint       string `json:"hint"`
	}{
		Error:      path + " is not readable under the MCP sandbox",
		UseInstead: "humanizer_detect",
		Hint: "read the file yourself and pass its content as the text param to humanizer_detect. " +
			"Do not retry humanizer_detect_file on other paths in the same directory; the whole directory is outside the sandbox. " +
			"Readable here: .md/.markdown/.txt under the allowRead roots in ~/.config/srt/humanizer.json, and /tmp paths.",
	})
	return fmt.Errorf("%s; use humanizer_detect instead: %w", redirect, err)
}

// steCLIForm is the humanizer ste command that runs the same check as in
// from a shell.
func steCLIForm(profile rules.Profile, in detectInput) string {
	form := "humanizer ste --profile " + string(profile) + " --repo " + in.Repo
	if in.Path != "" {
		form += " --path " + in.Path
	}
	return form
}

// repoGlossaryError turns a sandbox denial on the repo walk into a
// structured error whose use_instead field names cliForm, the CLI command
// (thismoon ADR-0028).
func repoGlossaryError(err error, repo, cliForm string) error {
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	redirect, _ := json.Marshal(struct {
		Error      string `json:"error"`
		UseInstead string `json:"use_instead"`
		Hint       string `json:"hint"`
	}{
		Error:      "the CONTEXT.md files under " + repo + " are not readable under the MCP sandbox",
		UseInstead: cliForm,
		Hint: "run the CLI from a shell, which is unsandboxed, and pipe the text on stdin. " +
			"Or call humanizer_detect again without repo to run the STE rules without the glossary.",
	})
	return fmt.Errorf("%s: %w", redirect, err)
}

func buildDetectOutput(findings []rules.Finding, notes []string) detectOutput {
	out := detectOutput{
		Findings: make([]detectFinding, 0, len(findings)),
		Summary:  rules.Summarize(findings),
		Engine:   "vale",
		Notes:    notes,
	}
	for _, f := range findings {
		out.Findings = append(out.Findings, detectFinding{
			RuleID:   f.RuleID,
			RuleName: f.Name,
			Category: f.Category,
			Severity: f.Severity,
			Line:     f.Line,
			Column:   f.Column,
			Match:    f.Match,
			Message:  f.Message,
			Link:     f.Link,
		})
	}
	return out
}
