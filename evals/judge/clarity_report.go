package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/mad01/humanizer/internal/judge"
)

const clarityNotes = `Recall: share of labeled spots that a finding's quote overlaps, over every rep.
False alarms: findings per 1000 words on the human cases, whose right answer is few or
none. Dropped: share of findings whose quote is not in the passage, which the judge
throws away. Retried: rows that took more than one HTTP call. Latency: the final HTTP
call only. Tokens: mean per row, summed over every HTTP call the row made. Cost: recorded
token usage at the model's list price. A finding on a labeled case that overlaps no
label counts neither way, since only the sure spots have a label. Rows that produced no
answer are in errors.jsonl and never in these numbers.`

const clarityHeader = "| arm | model | temp | effort | rows | err | retried | recall " +
	"| false alarms per 1000 words | dropped | p50 ms | p95 ms " +
	"| in tok | out tok | think tok | cost | cost per call |"

var clarityRule = strings.Repeat("|---", 17) + "|"

// ClarityStats is the clarity eval's per-arm headline. Rates are NaN when
// their denominator is empty.
type ClarityStats struct {
	Arm            Arm
	Rows           int
	Errors         int
	Retried        int
	Recall         float64
	FalseAlarms    float64 // findings per 1000 words on the human cases
	DroppedShare   float64
	LatencyP50     int64
	LatencyP95     int64
	MeanPrompt     float64
	MeanCompletion float64
	MeanReasoning  float64
	CostUSD        float64
}

// summarizeClarity computes the headline of arm from the rows and errors
// that belong to it.
func summarizeClarity(arm Arm, rows []ClarityRow, errs []ErrRow) ClarityStats {
	st := ClarityStats{Arm: arm}
	var latencies []int64
	var spots, found, humanWords, alarms, kept, dropped, in, out, think float64
	for _, r := range rows {
		if r.Variant != arm.ID {
			continue
		}
		st.Rows++
		if r.Attempts > 1 {
			st.Retried++
		}
		for _, s := range r.Spots {
			spots++
			if s.Found {
				found++
			}
		}
		if r.falseAlarmSet() {
			humanWords += float64(r.Words)
			alarms += float64(len(r.Findings))
		}
		kept += float64(len(r.Findings))
		dropped += float64(r.Dropped)
		latencies = append(latencies, r.LatencyMS)
		in += float64(r.PromptTokens)
		out += float64(r.CompletionTokens)
		think += float64(r.ReasoningTokens)
		st.CostUSD += r.CostUSD
	}
	for _, e := range errs {
		if e.Variant == arm.ID {
			st.Errors++
		}
	}
	n := float64(st.Rows)
	st.Recall = found / spots
	st.FalseAlarms = alarms / humanWords * 1000
	st.DroppedShare = dropped / (kept + dropped)
	st.LatencyP50, st.LatencyP95 = percentile(latencies, 0.50), percentile(latencies, 0.95)
	st.MeanPrompt, st.MeanCompletion, st.MeanReasoning = in/n, out/n, think/n
	return st
}

// clarityArmRow renders one arm's headline in clarityHeader's column order.
func clarityArmRow(st ClarityStats) string {
	cells := []string{
		st.Arm.ID, st.Arm.Model, tempCell(st.Arm), orDash(st.Arm.Effort),
		strconv.Itoa(st.Rows), strconv.Itoa(st.Errors), strconv.Itoa(st.Retried),
		pct(st.Recall), pts(st.FalseAlarms), pct(st.DroppedShare),
		strconv.FormatInt(st.LatencyP50, 10), strconv.FormatInt(st.LatencyP95, 10),
		fmt.Sprintf("%.0f", st.MeanPrompt), fmt.Sprintf("%.0f", st.MeanCompletion),
		fmt.Sprintf("%.0f", st.MeanReasoning), fmt.Sprintf("$%.3f", st.CostUSD),
		fmt.Sprintf("$%.5f", st.CostUSD/float64(max(st.Rows, 1))),
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

// writeClaritySummary renders the clarity eval's summary.md: the arm table,
// how often each labeled spot was found, the findings on the human cases,
// and the error classes.
func writeClaritySummary(
	w io.Writer,
	meta runMeta,
	cases []Case,
	rows []ClarityRow,
	errs []ErrRow,
) {
	human, humanWords := 0, 0
	splits := map[string]int{}
	for _, c := range cases {
		splits[c.Split]++
		if c.Label == "likely_human" {
			human++
			humanWords += c.Words
		}
	}
	fmt.Fprintf(w, "# Clarity eval: %s\n\n", meta.RunID)
	fmt.Fprintf(w, "%d cases (%d labeled, %d human with %d words; %d train, %d test), ",
		len(cases), len(cases)-human, human, humanWords, splits["train"], splits["test"])
	fmt.Fprintf(w, "%d reps, %d arms, %d rows, %d errors.\n\n",
		meta.Reps, len(meta.Arms), len(rows), len(errs))

	fmt.Fprintf(w, "## Arms\n\n%s\n%s\n", clarityHeader, clarityRule)
	for _, arm := range meta.Arms {
		fmt.Fprintln(w, clarityArmRow(summarizeClarity(arm, rows, errs)))
	}
	fmt.Fprintf(w, "\n%s\n\n", clarityNotes)

	writeSpotTable(w, "Labeled spots, found in reps", meta.Arms, spotTallies(rows))
	writeSpotTable(w, "Findings on the human cases, reported in reps", meta.Arms, alarmTallies(rows))
	writeErrors(w, errs)
}

// spotKey is one quote of one case.
type spotKey struct {
	caseID string
	kind   judge.ClarityKind
	quote  string
}

// spotTally counts, by arm, the reps that hit one quote.
type spotTally struct {
	hits map[string]int
	reps map[string]int // the reps of the case that gave a row
}

// spotTallies counts the reps that found each labeled spot.
func spotTallies(rows []ClarityRow) map[spotKey]spotTally {
	return tally(rows, func(r ClarityRow) map[spotKey]bool {
		hits := map[spotKey]bool{}
		for _, s := range r.Spots {
			hits[spotKey{r.ID, s.Kind, s.Quote}] = s.Found
		}
		return hits
	})
}

// alarmTallies counts the reps that reported each finding on a human case.
func alarmTallies(rows []ClarityRow) map[spotKey]spotTally {
	return tally(rows, func(r ClarityRow) map[spotKey]bool {
		hits := map[spotKey]bool{}
		if r.falseAlarmSet() {
			for _, f := range r.Findings {
				hits[spotKey{r.ID, f.Kind, f.Quote}] = true
			}
		}
		return hits
	})
}

// tally counts the reps that hit each quote hitsOf names in a row.
func tally(rows []ClarityRow, hitsOf func(ClarityRow) map[spotKey]bool) map[spotKey]spotTally {
	type caseArm struct{ caseID, arm string }
	reps := map[caseArm]int{}
	out := map[spotKey]spotTally{}
	for _, r := range rows {
		reps[caseArm{r.ID, r.Variant}]++
		for k, hit := range hitsOf(r) {
			if out[k].hits == nil {
				out[k] = spotTally{hits: map[string]int{}, reps: map[string]int{}}
			}
			if hit {
				out[k].hits[r.Variant]++
			}
		}
	}
	for ca, n := range reps {
		for k, t := range out {
			if k.caseID == ca.caseID {
				t.reps[ca.arm] = n
			}
		}
	}
	return out
}

func writeSpotTable(w io.Writer, title string, arms []Arm, tallies map[spotKey]spotTally) {
	fmt.Fprintf(w, "## %s\n\n", title)
	if len(tallies) == 0 {
		fmt.Fprint(w, "None.\n\n")
		return
	}
	fmt.Fprint(w, "| case | kind | quote |")
	for _, a := range arms {
		fmt.Fprintf(w, " %s |", a.ID)
	}
	fmt.Fprintf(w, "\n%s|\n", strings.Repeat("|---", 3+len(arms)))
	keys := make([]spotKey, 0, len(tallies))
	for k := range tallies {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b spotKey) int {
		return cmp.Or(cmp.Compare(a.caseID, b.caseID), cmp.Compare(a.kind, b.kind),
			cmp.Compare(a.quote, b.quote))
	})
	for _, k := range keys {
		fmt.Fprintf(w, "| %s | %s | %s |", k.caseID, k.kind, cell(k.quote))
		for _, a := range arms {
			fmt.Fprintf(w, " %d/%d |", tallies[k].hits[a.ID], tallies[k].reps[a.ID])
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w)
}

// writeClarityReview prints the clarity eval's sign-off document: every
// labeled spot with its literal wording, then the human cases. -list
// without -clarity prints the passages themselves.
func writeClarityReview(w io.Writer, cases []Case, labels map[string][]label) {
	counts := map[judge.ClarityKind]int{}
	var spots, human strings.Builder
	humanCases, humanWords := 0, 0
	for _, c := range cases {
		if c.Label == "likely_human" {
			humanCases++
			humanWords += c.Words
			fmt.Fprintf(&human, "| %s | %s | %d |\n", c.ID, c.Split, c.Words)
		}
		for _, l := range labels[c.ID] {
			counts[l.Kind]++
			fmt.Fprintf(&spots, "| %s | %s | %s | %s | %s |\n",
				c.ID, c.Split, l.Kind, cell(l.Quote), cell(l.Plainer))
		}
	}
	fmt.Fprint(w, "# Clarity eval cases\n\n## Labeled spots\n\n")
	for _, k := range judge.ClarityKinds {
		fmt.Fprintf(w, "%s: %d. ", k, counts[k])
	}
	fmt.Fprintf(w, "In %d cases.\n\n", len(cases)-humanCases)
	fmt.Fprintf(w, "| case | split | kind | quote | plainer |\n|---|---|---|---|---|\n%s", spots.String())
	fmt.Fprintf(w, "\n## Human cases, the false-alarm set\n\n%d cases, %d words.\n\n", humanCases, humanWords)
	fmt.Fprintf(w, "| case | split | words |\n|---|---|---|\n%s", human.String())
}
