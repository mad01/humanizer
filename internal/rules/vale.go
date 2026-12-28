package rules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mad01/humanizer"
	"github.com/mad01/thismoon/kit/agentdoc"
)

// defaultValeTimeout bounds a single vale invocation. The MCP SDK does
// not guarantee a deadline on incoming tool calls, so we supply one.
const defaultValeTimeout = 30 * time.Second

// ValeVersion is the vale release the style pack is validated against. CI
// pins it and the install hints name it; TestValeVersionPins holds the
// workflow and the docs to it.
const ValeVersion = "3.33.2"

// valeInstallCommands are the two ways to install ValeVersion.
const (
	valeMiseInstall = "mise use -g vale@" + ValeVersion
	valeGoInstall   = "go install github.com/vale-cli/vale/v3/cmd/vale@v" + ValeVersion
)

// valeExitAlerts is vale's exit code for a run that found an alert at error
// level. Any other non-zero code means vale could not lint the text.
const valeExitAlerts = 1

// valeWarningCode starts every warning vale writes to stderr.
const valeWarningCode = "W101 "

// Finding is a single vale alert, remapped into humanizer-flavored fields.
type Finding struct {
	RuleID   string `json:"rule_id"`
	Name     string `json:"rule_name,omitempty"`
	Category string `json:"category,omitempty"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Match    string `json:"match,omitempty"`
	Message  string `json:"message"`
	Link     string `json:"link,omitempty"`
}

// DetectOptions tunes a Detect call.
type DetectOptions struct {
	// CacheDir is where the Vale style pack gets extracted. If empty,
	// DefaultCacheDir() is used.
	CacheDir string
	// ValeBinary overrides the path to the `vale` CLI. Empty = "vale"
	// on $PATH.
	ValeBinary string
	// Extension tells vale which format to parse. Default ".md".
	Extension string
	// Rules restricts results to these rule IDs (full names like
	// "Humanizer.AIVocabulary"). Empty means no filter.
	Rules []string
	// MinSeverity filters findings below this level (suggestion|warning|error).
	// Empty means no filter.
	MinSeverity string
	// Timeout bounds a single vale invocation. Zero uses defaultValeTimeout.
	Timeout time.Duration
	// Profile fits the run to one kind of text: an STE profile runs its STE
	// rules instead of the Humanizer pack, and a text-type profile runs the
	// Humanizer pack with its length caps. Empty runs the Humanizer pack.
	Profile Profile
	// Glossary is a generated STE.Glossary rule (internal/glossary) added
	// to the run of an STE profile. Setting it on any other run is an error.
	Glossary []byte
}

// Status describes the state of the `vale` binary we depend on.
type Status struct {
	Installed   bool   `json:"installed"`
	Binary      string `json:"binary"`
	Version     string `json:"version,omitempty"`
	CacheDir    string `json:"cache_dir"`
	RuleCount   int    `json:"rule_count"`
	StylePack   string `json:"style_pack"`
	Error       string `json:"error,omitempty"`
	InstallHint string `json:"install_hint,omitempty"`
}

// CheckStatus reports whether vale is installed, its version, and the
// state of the cached style pack. Mirrors Vale-MCP's `vale_status` tool.
func CheckStatus(ctx context.Context, opts DetectOptions) Status {
	bin := binaryOrDefault(opts.ValeBinary)
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		if cd, err := DefaultCacheDir(); err == nil {
			cacheDir = cd
		}
	}
	s := Status{
		Binary:    bin,
		CacheDir:  cacheDir,
		RuleCount: len(All()),
		StylePack: "Humanizer, STE",
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		s.Error = err.Error()
		s.InstallHint = valeMiseInstall + ", or " + valeGoInstall
		return s
	}
	s.Binary = path
	s.Installed = true
	cmd := exec.CommandContext(ctx, bin, "--version")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil {
		s.Version = strings.TrimSpace(out.String())
	}
	return s
}

// Detect runs vale on text and returns findings annotated with metadata
// from the embedded rule pack (category + friendly name). The notes are the
// warnings vale printed during a run that worked, such as a rule it skipped
// for running out of time: without them a skipped rule reads as a clean one.
//
// Failure modes:
//   - Vale not installed: returns an error wrapping *ValeNotInstalledError
//     (stable type so callers can match it with errors.As).
//   - Pack extraction failed: wrapped os error.
//   - Vale process failed: wraps the process error, including stderr.
func Detect(
	ctx context.Context,
	text string,
	opts DetectOptions,
) (findings []Finding, notes []string, err error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil, nil
	}
	ext := opts.Extension
	if ext == "" {
		ext = ".md"
	}
	// Vale is most reliable linting a real file (stdin + --ext or --path
	// is brittle across versions).
	tmp, err := os.CreateTemp("", "humanizer-*"+ext)
	if err != nil {
		return nil, nil, fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return nil, nil, fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, nil, fmt.Errorf("close temp file: %w", err)
	}
	findings, notes, err = runVale(ctx, tmp.Name(), opts)
	for i := range notes {
		// The caller never saw the temp file, so its path means nothing there.
		notes[i] = strings.ReplaceAll(notes[i], tmp.Name(), "the text")
	}
	return findings, notes, agentdoc.Hint(err, humanizer.Facts())
}

// proseGlob is the section of a vale config with the settings for prose files,
// and proseExtensions are the extensions it matches. Both are case-sensitive.
// The embedded .vale.ini has the glob written out.
const proseGlob = "*.{md,markdown,txt}"

var proseExtensions = []string{".md", ".markdown", ".txt"}

// uncheckedFileNote is the note for a file no config has a section for. vale
// reports nothing on it, which without the note reads as clean prose.
func uncheckedFileNote(filePath string) string {
	return fmt.Sprintf(
		"the prose rules did not run on %s: they check %s files. "+
			"For Go source use humanizer_scan_go; pass other text to humanizer_detect.",
		filepath.Base(filePath), strings.Join(proseExtensions, ", "),
	)
}

// DetectFile is like Detect but lints a real file on disk instead of
// a text blob. Mirrors Vale-MCP's `check_file`. The file is passed
// directly to vale so its format detection uses the real extension. A file
// that is not in proseExtensions gets a note instead of findings.
func DetectFile(
	ctx context.Context,
	filePath string,
	opts DetectOptions,
) (findings []Finding, notes []string, err error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, nil, errors.New("rules: file path is required")
	}
	if _, err := os.Stat(filePath); err != nil {
		return nil, nil, fmt.Errorf("stat %s: %w", filePath, err)
	}
	findings, notes, err = runVale(ctx, filePath, opts)
	if err != nil {
		return nil, nil, agentdoc.Hint(err, humanizer.Facts())
	}
	if !slices.Contains(proseExtensions, filepath.Ext(filePath)) {
		notes = append(notes, uncheckedFileNote(filePath))
	}
	return findings, notes, nil
}

// runVale is the shared backbone for Detect / DetectFile: it runs vale on
// filePath and returns the filtered, enriched findings and vale's warnings.
func runVale(
	ctx context.Context,
	filePath string,
	opts DetectOptions,
) (findings []Finding, notes []string, err error) {
	filter, err := ruleFilter(opts.Profile, opts.Rules)
	if err != nil {
		return nil, nil, err
	}
	spec, _ := opts.Profile.Spec()
	if spec.Kind != KindSTE && len(opts.Glossary) > 0 {
		return nil, nil, needsSTE("a glossary", opts.Profile)
	}
	if len(opts.Glossary) == 0 && slices.Contains(opts.Rules, glossaryRuleID) {
		return nil, nil, errors.New(
			"rules: " + glossaryRuleID + " has no glossary to check: " +
				"pass a repo whose CONTEXT.md files have _Avoid_ lines that apply to this text",
		)
	}
	cfg, err := prepareConfig(opts, spec)
	if err != nil {
		return nil, nil, err
	}
	bin := binaryOrDefault(opts.ValeBinary)
	if _, err := exec.LookPath(bin); err != nil {
		return nil, nil, &ValeNotInstalledError{Binary: bin}
	}
	findings, notes, err = execVale(ctx, bin, cfg, filePath, opts.Timeout)
	if err != nil {
		return nil, nil, err
	}
	opts.Rules = filter
	return filterAndEnrich(findings, opts, spec), notes, nil
}

// prepareConfig extracts what the run needs into the cache directory and
// returns the vale config to run with: the STE run directory's for an STE
// profile, the profile's own beside the extracted Humanizer pack for a
// text-type one, and the pack's otherwise.
func prepareConfig(opts DetectOptions, spec ProfileSpec) (string, error) {
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		cd, err := DefaultCacheDir()
		if err != nil {
			return "", err
		}
		cacheDir = cd
	}
	if spec.Kind == KindSTE {
		cfg, err := ensureSTERunDir(cacheDir, opts.Glossary)
		if err != nil {
			return "", fmt.Errorf("prepare STE run dir: %w", err)
		}
		return cfg, nil
	}
	if err := EnsurePack(cacheDir); err != nil {
		return "", fmt.Errorf("extract vale pack: %w", err)
	}
	if spec.Kind == KindText {
		cfg, err := ensureTextConfig(cacheDir, spec)
		if err != nil {
			return "", fmt.Errorf("write %s profile config: %w", spec.Name, err)
		}
		return cfg, nil
	}
	return filepath.Join(cacheDir, valeIniName), nil
}

// execVale runs vale with config cfg on filePath under a timeout and parses
// its JSON output. The notes are the warnings on vale's stderr.
//
// --no-global keeps the config in the user's config folder out of the run: it
// can switch rules off or add styles, so the findings would depend on the
// machine. --no-color keeps FORCE_COLOR from styling the warnings.
func execVale(
	ctx context.Context,
	bin, cfg, filePath string,
	timeout time.Duration,
) (findings []Finding, notes []string, err error) {
	if timeout <= 0 {
		timeout = defaultValeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(
		ctx, bin,
		"--config", cfg,
		"--no-global",
		"--no-color",
		"--no-wrap",
		"--output=JSON",
		filePath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// valeExitAlerts with JSON on stdout is a run that worked. On any other
	// failure stdout proves nothing: a vale that could not lint the file still
	// prints an empty result there, which would read as clean text.
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, nil, fmt.Errorf("vale: %w", err)
		}
		if ee.ExitCode() != valeExitAlerts || stdout.Len() == 0 {
			return nil, nil, fmt.Errorf("vale: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
	}
	findings, err = parseValeJSON(stdout.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf(
			"parse vale output: %w (stderr: %s)",
			err,
			strings.TrimSpace(stderr.String()),
		)
	}
	return findings, parseValeWarnings(stderr.String()), nil
}

// parseValeWarnings splits what vale wrote to stderr into one note per line,
// without the warning code. A line of another shape stays as it is, so
// nothing vale says gets lost.
func parseValeWarnings(stderr string) []string {
	var notes []string
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(strings.TrimPrefix(line, valeWarningCode))
		if line != "" {
			notes = append(notes, "vale: "+line)
		}
	}
	return notes
}

func binaryOrDefault(bin string) string {
	if bin == "" {
		return "vale"
	}
	return bin
}

// valeAlert matches vale's --output=JSON payload shape.
type valeAlert struct {
	Check       string `json:"Check"`
	Description string `json:"Description"`
	Line        int    `json:"Line"`
	Link        string `json:"Link"`
	Match       string `json:"Match"`
	Message     string `json:"Message"`
	Severity    string `json:"Severity"`
	Span        []int  `json:"Span"`
}

// parseValeJSON accepts either the map shape vale emits for files
//
//	{"stdin.md": [ {alert...}, ... ]}
//
// or an empty object (no findings) or an empty array.
func parseValeJSON(data []byte) ([]Finding, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) ||
		bytes.Equal(trimmed, []byte("[]")) {
		return nil, nil
	}
	// Most common: top-level map of filename -> alerts.
	byFile := map[string][]valeAlert{}
	if err := json.Unmarshal(data, &byFile); err != nil {
		// Fallback: some Vale versions emit a plain array when reading stdin.
		var flat []valeAlert
		if err2 := json.Unmarshal(data, &flat); err2 == nil {
			return alertsToFindings(flat), nil
		}
		return nil, err
	}
	var alerts []valeAlert
	for _, as := range byFile {
		alerts = append(alerts, as...)
	}
	return alertsToFindings(alerts), nil
}

func alertsToFindings(alerts []valeAlert) []Finding {
	out := make([]Finding, 0, len(alerts))
	for _, a := range alerts {
		col := 0
		if len(a.Span) > 0 {
			col = a.Span[0]
		}
		out = append(out, Finding{
			RuleID:   a.Check,
			Severity: a.Severity,
			Line:     a.Line,
			Column:   col,
			Match:    a.Match,
			Message:  a.Message,
			Link:     a.Link,
		})
	}
	return out
}

// filterAndEnrich drops findings that don't match the caller's filter
// and annotates the rest with humanizer rule metadata (friendly name +
// category) and the cap a text-type profile set. The metadata comes from the
// rules registry, which is cached across calls.
func filterAndEnrich(findings []Finding, opts DetectOptions, spec ProfileSpec) []Finding {
	allowID := map[string]struct{}{}
	for _, id := range opts.Rules {
		allowID[id] = struct{}{}
	}
	meta := byID()
	out := make([]Finding, 0, len(findings))
	for _, f := range findings {
		if len(allowID) > 0 {
			if _, ok := allowID[f.RuleID]; !ok {
				continue
			}
		}
		if !MeetsSeverity(f.Severity, opts.MinSeverity) {
			continue
		}
		if m, ok := meta[f.RuleID]; ok {
			if f.Name == "" {
				f.Name = m.Name
			}
			if f.Category == "" {
				f.Category = m.Category
			}
		}
		f.Message += spec.capNote(f.RuleID)
		out = append(out, f)
	}
	return out
}

// MeetsSeverity reports whether severity is at floor or above. An empty floor
// passes every severity.
func MeetsSeverity(severity, floor string) bool {
	return severityRank(severity) >= severityRank(floor)
}

// severityRank orders vale's levels. "" (unset) matches anything >= suggestion.
func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "suggestion", "info", "":
		return 1
	case "warning", "warn":
		return 2
	case "error", "err":
		return 3
	}
	return 0
}

// ValeNotInstalledError is the error Detect and DetectFile wrap when the
// `vale` binary is not on PATH. Its message names the install commands.
type ValeNotInstalledError struct{ Binary string }

func (e *ValeNotInstalledError) Error() string {
	return fmt.Sprintf(
		"vale binary %q not found on PATH; install with `%s` or `%s`",
		e.Binary, valeMiseInstall, valeGoInstall,
	)
}
