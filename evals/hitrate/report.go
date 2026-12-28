package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/mad01/humanizer/internal/rules"
)

// ruleStats is how often one rule fired on the corpus.
type ruleStats struct {
	id       string
	level    string
	files    int
	findings int
}

// tally counts the findings of docs per rule. Every rule in pack gets a row,
// also one that never fired. The rows go from the most files hit to the least.
func tally(docs []document, pack []rules.Rule) []ruleStats {
	files, findings := map[string]int{}, map[string]int{}
	for _, d := range docs {
		seen := map[string]bool{}
		for _, f := range d.findings {
			findings[f.RuleID]++
			if !seen[f.RuleID] {
				seen[f.RuleID] = true
				files[f.RuleID]++
			}
		}
	}
	stats := make([]ruleStats, 0, len(pack))
	for _, r := range pack {
		stats = append(stats, ruleStats{
			id: r.ID, level: r.DefaultSeverity, files: files[r.ID], findings: findings[r.ID],
		})
	}
	slices.SortFunc(stats, func(a, b ruleStats) int {
		return cmp.Or(
			cmp.Compare(b.files, a.files),
			cmp.Compare(b.findings, a.findings),
			cmp.Compare(a.id, b.id),
		)
	})
	return stats
}

// writeReport prints the corpus size, a table of the rules that fired and the
// list of those that did not. It quotes no text of the corpus.
func writeReport(w io.Writer, label string, docs []document, pack []rules.Rule) {
	words := 0
	for _, d := range docs {
		words += d.words
	}
	fmt.Fprintf(w, "## %s\n\n", label)
	fmt.Fprintf(w, "%d files, %d words, %d rules.\n\n", len(docs), words, len(pack))
	fmt.Fprintln(w, "| rule | level | files hit | share of files | findings | per 1000 words |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|")
	var silent []string
	for _, s := range tally(docs, pack) {
		if s.findings == 0 {
			silent = append(silent, strings.TrimPrefix(s.id, "Humanizer."))
			continue
		}
		fmt.Fprintf(w, "| %s | %s | %d | %.0f%% | %d | %.2f |\n",
			strings.TrimPrefix(s.id, "Humanizer."), s.level, s.files,
			100*float64(s.files)/float64(len(docs)), s.findings,
			1000*float64(s.findings)/float64(max(words, 1)))
	}
	fmt.Fprintf(w, "\nNo finding (%d rules): %s.\n", len(silent), strings.Join(silent, ", "))
}

// writeHits prints every finding with the text it matched, to judge a rule by.
func writeHits(w io.Writer, docs []document) {
	for _, d := range docs {
		for _, f := range d.findings {
			fmt.Fprintf(w, "%s:%d:%d: %s: %q\n", d.name, f.Line, f.Column, f.RuleID, f.Match)
		}
	}
}
