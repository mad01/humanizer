package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/mad01/humanizer/internal/rules"
	"github.com/mad01/humanizer/internal/voice"
)

var (
	detectMinSeverity string
	detectRules       []string
	detectProfile     string
	detectJSON        bool
	detectStatistical bool
	detectMaxWords    int
)

var detectCmd = &cobra.Command{
	Use:   "detect [file]",
	Short: "Scan text for AI-writing patterns",
	Long: `Scan text (from a file or stdin) for AI-writing patterns using the bundled
Vale Humanizer style pack. Prints findings grouped by severity.

With --profile (experimental), the length caps fit one type of text; every
other rule stays the same. "humanizer rules profiles" lists the types and
their limits.

With --json, emits the same payload humanizer_detect would return over MCP.
With --statistical, runs the size-gated statistical checks (sentence-length
uniformity, contraction rate, heading density, anaphora, ...) instead of
the Vale span rules: the humanizer_detect_statistical payload. There
--profile adds the limits on the text as a whole, such as the mean sentence
length of a blog post, and --max-words sets the word budget of a message.
Run detect both ways to check a text against all of its profile.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runDetect,
}

func init() {
	detectCmd.Flags().
		StringVar(&detectMinSeverity, "min-severity", "", "filter findings below this severity (suggestion|warning|error)")
	detectCmd.Flags().
		StringSliceVar(&detectRules, "rule", nil, "restrict detection to this rule ID (repeatable)")
	detectCmd.Flags().StringVar(&detectProfile, "profile", "",
		"experimental: use the limits for this type of text ("+
			rules.ProfileNames(rules.KindText)+")")
	detectCmd.Flags().BoolVar(&detectJSON, "json", false, "emit findings as JSON")
	detectCmd.Flags().
		BoolVar(&detectStatistical, "statistical", false, "run statistical checks instead of Vale span rules")
	detectCmd.Flags().IntVar(&detectMaxWords, "max-words", 0,
		"experimental: word budget in place of the profile's own; needs --statistical --profile message")
	rootCmd.AddCommand(detectCmd)
}

func runDetect(cmd *cobra.Command, args []string) error {
	if detectStatistical {
		return runDetectStatistical(cmd, args)
	}
	if cmd.Flags().Changed("max-words") {
		return errors.New("--max-words sets a limit of the statistical checks: add --statistical")
	}
	profile, err := textProfile()
	if err != nil {
		return err
	}
	if err := rules.CheckRuleIDs(detectRules); err != nil {
		return err
	}
	text, err := readInput(args)
	if err != nil {
		return err
	}
	findings, notes, err := rules.Detect(context.Background(), text, rules.DetectOptions{
		Rules:       detectRules,
		MinSeverity: detectMinSeverity,
		Profile:     profile,
	})
	if err != nil {
		notInstalled := &rules.ValeNotInstalledError{}
		if errors.As(err, &notInstalled) {
			fmt.Fprintln(cmd.ErrOrStderr(), err)
			return err
		}
		return err
	}
	printNotes(cmd.ErrOrStderr(), notes)
	if detectJSON {
		return printFindingsJSON(cmd.OutOrStdout(), profile, findings, notes)
	}
	printFindings(cmd.OutOrStdout(), findings)
	return nil
}

// textProfile resolves --profile, which is empty for a run with the pack's own
// caps.
func textProfile() (rules.Profile, error) {
	if detectProfile == "" {
		return "", nil
	}
	return rules.ParseProfile(detectProfile, rules.KindText)
}

// detectPayload is the --json output of a run of the Vale rules: the
// humanizer_detect shape (docs/adr/0001).
type detectPayload struct {
	Findings []rules.Finding `json:"findings"`
	Summary  rules.Summary   `json:"summary"`
	Engine   string          `json:"engine"`
	Profile  rules.Profile   `json:"profile,omitempty"`
	Notes    []string        `json:"notes,omitempty"`
}

func printFindingsJSON(
	w io.Writer,
	profile rules.Profile,
	findings []rules.Finding,
	notes []string,
) error {
	if findings == nil {
		findings = []rules.Finding{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(detectPayload{
		Findings: findings,
		Summary:  rules.Summarize(findings),
		Engine:   "vale",
		Profile:  profile,
		Notes:    notes,
	})
}

// statPayload is the --json output of a run of the statistical checks: the
// humanizer_detect_statistical shape (docs/adr/0001). Profile is the voice
// profile, so the name of the text-type profile that ran is TextProfile.
type statPayload struct {
	Findings    []voice.StatFinding `json:"findings"`
	Profile     voice.Profile       `json:"profile"`
	TextProfile rules.Profile       `json:"text_profile,omitempty"`
	Summary     rules.Summary       `json:"summary"`
	Engine      string              `json:"engine"`
}

func runDetectStatistical(cmd *cobra.Command, args []string) error {
	var maxWords *int
	if cmd.Flags().Changed("max-words") {
		maxWords = &detectMaxWords
	}
	spec, err := rules.StatisticalProfile(detectProfile, maxWords)
	if err != nil {
		return err
	}
	if err := voice.CheckRuleIDs(detectRules, spec); err != nil {
		return err
	}
	text, err := readInput(args)
	if err != nil {
		return err
	}
	findings, profile := voice.CheckText(text, spec)
	findings = voice.Narrow(findings, detectRules, detectMinSeverity)
	if detectJSON {
		return printStatFindingsJSON(cmd.OutOrStdout(), statPayload{
			Findings:    findings,
			Profile:     profile,
			TextProfile: spec.Name,
		})
	}
	printStatFindings(cmd.OutOrStdout(), findings)
	return nil
}

// printStatFindingsJSON writes payload with the summary of its findings.
func printStatFindingsJSON(w io.Writer, payload statPayload) error {
	if payload.Findings == nil {
		payload.Findings = []voice.StatFinding{}
	}
	payload.Engine = "statistical"
	payload.Summary = rules.NewSummary()
	for _, f := range payload.Findings {
		payload.Summary.Add(f.Severity, f.Category, f.RuleID)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func printStatFindings(w io.Writer, findings []voice.StatFinding) {
	if len(findings) == 0 {
		fmt.Fprintln(w, "no statistical findings")
		return
	}
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Severity]++
		fmt.Fprintf(w, "%s  [%s]  %s\n", severityBadge(f.Severity), f.RuleID, f.Message)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%d findings (error=%d warning=%d suggestion=%d)\n",
		len(findings), counts["error"], counts["warning"], counts["suggestion"])
}

func readInput(args []string) (string, error) {
	if len(args) == 0 || args[0] == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return "", fmt.Errorf("read %s: %w", args[0], err)
	}
	return string(data), nil
}

// printNotes writes the warnings about a run to stderr, so they are visible
// without changing the findings on stdout. A --json payload has them too.
func printNotes(stderr io.Writer, notes []string) {
	for _, n := range notes {
		fmt.Fprintf(stderr, "humanizer: %s\n", n)
	}
}

func printFindings(w io.Writer, findings []rules.Finding) {
	if len(findings) == 0 {
		fmt.Fprintln(w, "no findings")
		return
	}
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Severity]++
		line := fmt.Sprintf(
			"%s:%d:%d  [%s]  %s: %s",
			severityBadge(f.Severity),
			f.Line,
			f.Column,
			f.RuleID,
			f.Match,
			f.Message,
		)
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%d findings (error=%d warning=%d suggestion=%d)\n",
		len(findings), counts["error"], counts["warning"], counts["suggestion"])
}

func severityBadge(s string) string {
	switch s {
	case "error":
		return "ERR "
	case "warning":
		return "WARN"
	case "suggestion":
		return "INFO"
	}
	return " ?  "
}
