package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/mad01/humanizer/internal/judge"
	"github.com/mad01/thismoon/kit/llm"
	"github.com/mad01/thismoon/kit/progstatus"
)

var (
	judgeBackend string
	judgeModel   string
	judgeClarity bool
	judgeJSON    bool
)

const judgeTimeout = 90 * time.Second

var judgeCmd = &cobra.Command{
	Use:   "judge [file]",
	Short: "LLM judgment: does this passage read as AI-written, or where is it unclear?",
	Long: `Send text (from a file or stdin) to an LLM judge for a whole-passage
AI/human verdict. This is the fuzzy complement to the deterministic layers:
'detect' matches spans, 'detect --statistical' measures the sample, 'judge'
reads the passage the way a human reader does. Run all three for coverage.

--clarity asks another question and gives no verdict: where does the wording
make a reader stop? Each finding has a line, a kind (figure_of_speech or
name_change), the quoted words, the problem and a plainer wording. It finds
about half of the unclear spots, so no findings does not prove the passage
clear. Use it on prose a person will read, not on fiction. Every finding is a
suggestion the writer may decline.

The backend comes from the environment: HUMANIZER_BACKEND forces one,
otherwise the first configured provider wins. LITELLM_BASE_URL selects a
LiteLLM proxy (model claude-haiku-5-5, optional LITELLM_API_KEY);
else OPENROUTER_API_KEY selects OpenRouter (model anthropic/claude-haiku-5.5).
Override the model with --model or HUMANIZER_MODEL. --backend claude runs the
claude CLI on PATH as one headless turn; it is opt-in and never auto-picked.
Without any provider configured the command fails; the deterministic commands
keep working offline.

Verdicts are advisory. Treat likely_ai sections as rewrite targets alongside
detect findings, not as ground truth. The exit code is 0 for every answer, in
both modes and with findings present; only a failed run exits with another one.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runJudge,
}

func init() {
	judgeCmd.Flags().
		StringVar(&judgeBackend, "backend", "", "force an LLM backend (litellm, openrouter, claude); default auto-detects litellm or openrouter from env")
	judgeCmd.Flags().
		StringVar(&judgeModel, "model", "", "override the backend's default model id")
	judgeCmd.Flags().
		BoolVar(&judgeClarity, "clarity", false, "report unclear spots with a plainer wording for each, instead of a verdict")
	judgeCmd.Flags().BoolVar(&judgeJSON, "json", false, "emit the result as JSON")
	rootCmd.AddCommand(judgeCmd)
}

func runJudge(cmd *cobra.Command, args []string) error {
	status := progstatus.New("humanizer")
	text, err := readInput(args)
	if err != nil {
		return err
	}
	b, err := judge.Select(judgeBackend, judgeModel)
	if err != nil {
		if errors.Is(err, llm.ErrNoBackend) {
			return fmt.Errorf(
				"%w; the deterministic passes (detect, detect --statistical) work without one",
				err,
			)
		}
		return err
	}
	status.Working("judging " + judgeTarget(args))
	ctx, cancel := context.WithTimeout(cmd.Context(), judgeTimeout)
	defer cancel()
	ask := askVerdict
	if judgeClarity {
		ask = askClarity
	}
	res, err := ask(ctx, b, text)
	if err != nil {
		status.Error(err.Error())
		return err
	}
	status.Done(res.status)
	printNotes(cmd.ErrOrStderr(), res.notes)
	if judgeJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(res.payload)
	}
	res.print(cmd.OutOrStdout())
	return nil
}

// judgeResult is one mode's answer, ready to report.
type judgeResult struct {
	payload any             // what --json prints
	status  string          // the terminal's status line
	notes   []string        // warnings for stderr
	print   func(io.Writer) // the plain listing
}

func askVerdict(ctx context.Context, b llm.Backend, text string) (judgeResult, error) {
	v, err := judge.Run(ctx, b, text)
	if err != nil {
		return judgeResult{}, err
	}
	return judgeResult{
		payload: v,
		status:  fmt.Sprintf("verdict %s, confidence %.2f", v.Verdict, v.Confidence),
		print:   func(out io.Writer) { printVerdict(out, v) },
	}, nil
}

func askClarity(ctx context.Context, b llm.Backend, text string) (judgeResult, error) {
	c, err := judge.RunClarity(ctx, b, text)
	if err != nil {
		return judgeResult{}, err
	}
	return judgeResult{
		payload: c,
		status:  fmt.Sprintf("clarity findings: %d", len(c.Findings)),
		notes:   c.Notes,
		print:   func(out io.Writer) { printClarity(out, c) },
	}, nil
}

func printVerdict(out io.Writer, v *judge.Verdict) {
	fmt.Fprintf(
		out,
		"verdict: %s (confidence %.2f, %s %s)\n",
		v.Verdict,
		v.Confidence,
		v.Backend,
		v.Model,
	)
	fmt.Fprintf(out, "summary: %s\n", v.Summary)
	if len(v.Signals) > 0 {
		fmt.Fprintln(out)
		for _, s := range v.Signals {
			fmt.Fprintf(out, "%s  %s: %q\n", severityBadge(s.Severity), s.Pattern, s.Excerpt)
		}
	}
}

// printClarity prints the summary and then one block per finding.
func printClarity(out io.Writer, c *judge.Clarity) {
	fmt.Fprintf(out, "clarity findings: %d (%s %s)\n", len(c.Findings), c.Backend, c.Model)
	fmt.Fprintf(out, "summary: %s\n", c.Summary)
	for _, f := range c.Findings {
		fmt.Fprintf(out, "\nline %d  %s\n", f.Line, f.Kind)
		fmt.Fprintf(out, "  quote:   %q\n", f.Quote)
		fmt.Fprintf(out, "  problem: %s\n", f.Problem)
		fmt.Fprintf(out, "  plainer: %q\n", f.Plainer)
	}
}

// judgeTarget names the judged text for the terminal's status line: the
// file argument's base name, or stdin.
func judgeTarget(args []string) string {
	if len(args) == 0 || args[0] == "-" {
		return "stdin"
	}
	return filepath.Base(args[0])
}
