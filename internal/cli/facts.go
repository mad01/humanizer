package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mad01/humanizer/internal/facts"
)

const (
	// factsExitMissing is the exit code when the rewrite lost a fact.
	factsExitMissing = 1
	// factsExitError is the exit code when the check could not run.
	factsExitError = 2
	// factsMaxValue is how much of a long fact, such as a code block, the
	// plain output shows.
	factsMaxValue = 80
)

var factsJSON bool

var factsCmd = &cobra.Command{
	Use:   "facts <before-file> <after-file>",
	Short: "List the hard facts a rewrite lost or added",
	Long: `Compare a text before and after a rewrite and list the hard facts that went
missing or were added. Hard facts are numbers, dates and times, URLs, email
addresses, code, quotes of four words or more, and names. A fact that stood
twice and now stands once is missing too, and the output shows both counts.

The check is deterministic and offline. It compares facts, not meaning, so a
changed claim with the same facts in it passes. One of the two files can be
"-" for stdin.

Exit codes: 0 nothing missing, 1 a fact is missing, 2 error. An added fact
alone does not fail the check, but read it: an added number is an invented
one.`,
	Example: `  humanizer facts draft.md draft.rewritten.md
  humanizer facts --json draft.md draft.rewritten.md
  pbpaste | humanizer facts draft.md -`,
	Args: func(cmd *cobra.Command, args []string) error {
		return withExitCode(factsExitError, cobra.ExactArgs(2)(cmd, args))
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return withExitCode(factsExitError, runFacts(cmd, args[0], args[1]))
	},
}

func init() {
	factsCmd.Flags().BoolVar(&factsJSON, "json", false, "emit the result as JSON")
	factsCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return withExitCode(factsExitError, err)
	})
	rootCmd.AddCommand(factsCmd)
}

func runFacts(cmd *cobra.Command, beforeFile, afterFile string) error {
	if beforeFile == "-" && afterFile == "-" {
		return errors.New("only one of the two files can be stdin")
	}
	before, err := readInput([]string{beforeFile})
	if err != nil {
		return err
	}
	if strings.TrimSpace(before) == "" {
		return fmt.Errorf("%s is empty: there is nothing to compare", beforeFile)
	}
	after, err := readInput([]string{afterFile})
	if err != nil {
		return err
	}

	diff := facts.Compare(before, after)
	if factsJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if err := enc.Encode(diff); err != nil {
			return err
		}
	} else {
		printFacts(cmd.OutOrStdout(), diff)
	}
	if len(diff.Missing) > 0 {
		pendingExitCode = factsExitMissing
	}
	return nil
}

func printFacts(w io.Writer, diff facts.Diff) {
	for _, c := range diff.Missing {
		fmt.Fprintf(w, "missing  %-6s  line %-4d  %d -> %d  %s\n",
			c.Kind, c.Line, c.BeforeCount, c.AfterCount, shortFact(c.Value))
	}
	for _, c := range diff.Added {
		fmt.Fprintf(w, "added    %-6s  %-9s  %d -> %d  %s\n",
			c.Kind, "", c.BeforeCount, c.AfterCount, shortFact(c.Value))
	}
	fmt.Fprintf(w, "%d missing, %d added (%d facts before, %d after)\n",
		diff.Summary.Missing, diff.Summary.Added,
		diff.Summary.FactsBefore, diff.Summary.FactsAfter)
}

// shortFact puts a fact on one line and cuts a long one.
func shortFact(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if runes := []rune(value); len(runes) > factsMaxValue {
		return string(runes[:factsMaxValue]) + "..."
	}
	return value
}
