package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/mad01/humanizer/internal/judge"
	"github.com/mad01/thismoon/kit/llm"
)

// clarityArm is the clarity eval's one default arm: the model the judge
// uses when nothing overrides it, at the provider's defaults.
const clarityArm = "haiku55"

// label is one labeled spot of the clarity eval: words of a case that are
// surely a figure of speech or a name change, and the literal wording that
// makes it so. For a name change that is the first name.
type label struct {
	Case    string            `json:"case"`
	Kind    judge.ClarityKind `json:"kind"`
	Quote   string            `json:"quote"`
	Plainer string            `json:"plainer"`
}

// loadLabels reads the label file at path, as labels by case id, and checks
// it against cases.
func loadLabels(path string, cases []Case) (map[string][]label, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var all []label
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	byCase := map[string][]label{}
	for i, l := range all {
		if err := checkLabel(l, byCase[l.Case], cases); err != nil {
			return nil, fmt.Errorf("%s: label %d (%s): %w", path, i+1, l.Case, err)
		}
		byCase[l.Case] = append(byCase[l.Case], l)
	}
	return byCase, nil
}

// checkLabel checks l against the case it names and the labels that case
// has already. The quote is in the passage exactly once, so a finding that
// overlaps it is about that spot.
func checkLabel(l label, earlier []label, cases []Case) error {
	i := slices.IndexFunc(cases, func(c Case) bool { return c.ID == l.Case })
	switch {
	case i < 0:
		return errors.New("no such case")
	case cases[i].Label == "likely_human":
		return errors.New("a human case is in the false-alarm set and takes no label")
	case !slices.Contains(judge.ClarityKinds, l.Kind):
		return fmt.Errorf("unknown kind %q", l.Kind)
	case strings.TrimSpace(l.Plainer) == "":
		return errors.New("no plainer wording")
	}
	places := spans(cases[i].Text, l.Quote)
	if len(places) != 1 {
		return fmt.Errorf("quote %q is in the passage %d times, want once", l.Quote, len(places))
	}
	if slices.ContainsFunc(earlier, func(e label) bool {
		return overlaps(places, spans(cases[i].Text, e.Quote))
	}) {
		return fmt.Errorf("quote %q overlaps another label", l.Quote)
	}
	return nil
}

// clarityCases keeps what the clarity eval measures: the cases with a
// labeled spot, for recall, and the human ones, for false alarms. The other
// cases have no right answer here.
func clarityCases(cases []Case, labels map[string][]label) []Case {
	var out []Case
	for _, c := range cases {
		if len(labels[c.ID]) > 0 || c.Label == "likely_human" {
			out = append(out, c)
		}
	}
	return out
}

type span struct{ start, end int }

// spans returns every place quote is in text, both with their whitespace
// folded the way the judge folds it.
func spans(text, quote string) []span {
	text = strings.Join(strings.Fields(text), " ")
	quote = strings.Join(strings.Fields(quote), " ")
	if quote == "" {
		return nil
	}
	var out []span
	for from := 0; ; {
		i := strings.Index(text[from:], quote)
		if i < 0 {
			return out
		}
		out = append(out, span{from + i, from + i + len(quote)})
		from += i + 1
	}
}

func overlaps(a, b []span) bool {
	for _, x := range a {
		for _, y := range b {
			if x.start < y.end && y.start < x.end {
				return true
			}
		}
	}
	return false
}

// clarityAnswer is what a clarity call saves: the published result, plus
// the count of dropped findings, which the result has only in words.
type clarityAnswer struct {
	judge.Clarity
	Dropped int `json:"dropped"`
}

func askClarity(ctx context.Context, b llm.Backend, text string) (*clarityAnswer, error) {
	c, err := judge.RunClarity(ctx, b, text)
	if err != nil {
		return nil, err
	}
	return &clarityAnswer{Clarity: *c, Dropped: c.Dropped}, nil
}

// clarityEval is the unclear spots of each passage, scored against labels.
func clarityEval(labels map[string][]label) evalKind[clarityAnswer, ClarityRow] {
	return evalKind[clarityAnswer, ClarityRow]{
		name:        "clarity",
		prompt:      judge.ClarityPrompt,
		defaultArms: clarityArm,
		ask:         askClarity,
		logLine: func(a clarityAnswer) string {
			return fmt.Sprintf("%2d findings, %d dropped", len(a.Findings), a.Dropped)
		},
		row: func(j job, c callRecord[clarityAnswer]) ClarityRow {
			return clarityRow(j, c, labels[j.c.ID])
		},
		list: func(w io.Writer, cases []Case) { writeClarityReview(w, cases, labels) },
		summary: func(w io.Writer, m runMeta, cases []Case, rows []ClarityRow, errs []ErrRow) {
			writeClaritySummary(w, m, cases, rows, errs)
		},
		oracle: func(w io.Writer, cases []Case, reps int, null string) error {
			if null != "" {
				return errors.New("-null grades a constant verdict, and the clarity eval has none")
			}
			return printClarityOracle(w, cases, labels, reps)
		},
	}
}

// ClarityRow is one scored (case, arm, rep) result of the clarity eval.
// Token counts, latency and attempts mean what they mean in Row.
type ClarityRow struct {
	ID               string                 `json:"id"`
	Bucket           string                 `json:"bucket"`
	Split            string                 `json:"split"`
	Label            string                 `json:"label"`
	Variant          string                 `json:"variant"`
	Rep              int                    `json:"rep"`
	Words            int                    `json:"words"`
	Spots            []spotResult           `json:"spots"` // the case's labeled spots
	Findings         []judge.ClarityFinding `json:"findings"`
	Dropped          int                    `json:"dropped"`
	Summary          string                 `json:"summary"`
	Model            string                 `json:"model"`
	PromptTokens     int                    `json:"prompt_tokens"`
	CompletionTokens int                    `json:"completion_tokens"`
	ReasoningTokens  int                    `json:"reasoning_tokens"`
	CostUSD          float64                `json:"cost_usd"`
	LatencyMS        int64                  `json:"latency_ms"`
	Attempts         int                    `json:"attempts"`
	Trace            string                 `json:"trace"`
}

// spotResult is one labeled spot and whether a finding overlaps it.
type spotResult struct {
	Kind  judge.ClarityKind `json:"kind"`
	Quote string            `json:"quote"`
	Found bool              `json:"found"`
}

func (r ClarityRow) key() rowKey { return rowKey{arm: r.Variant, caseID: r.ID, rep: r.Rep} }

// falseAlarmSet reports whether the row's findings count as false alarms.
func (r ClarityRow) falseAlarmSet() bool { return r.Label == "likely_human" }

// clarityRow builds the scored row of c, the call j made, against the
// labels as they are now.
func clarityRow(j job, c callRecord[clarityAnswer], labels []label) ClarityRow {
	return ClarityRow{
		ID: j.c.ID, Bucket: j.c.Bucket, Split: j.c.Split, Label: j.c.Label,
		Variant: j.arm.ID, Rep: j.rep, Words: j.c.Words,
		Spots:    gradeSpots(j.c.Text, labels, c.Answer.Findings),
		Findings: c.Answer.Findings, Dropped: c.Answer.Dropped, Summary: c.Answer.Summary,
		Model: c.Model, PromptTokens: c.PromptTokens, CompletionTokens: c.CompletionTokens,
		ReasoningTokens: c.ReasoningTokens,
		CostUSD:         costUSD(j.arm.Model, c.PromptTokens, c.CompletionTokens),
		LatencyMS:       c.LatencyMS, Attempts: c.Attempts, Trace: c.Trace,
	}
}

// gradeSpots marks each labeled spot that a finding's quote overlaps in
// text. The finding's kind does not have to match: some spots are both.
func gradeSpots(text string, labels []label, findings []judge.ClarityFinding) []spotResult {
	out := []spotResult{}
	for _, l := range labels {
		place := spans(text, l.Quote)
		out = append(out, spotResult{
			Kind: l.Kind, Quote: l.Quote,
			Found: slices.ContainsFunc(findings, func(f judge.ClarityFinding) bool {
				return overlaps(place, spans(text, f.Quote))
			}),
		})
	}
	return out
}

// printClarityOracle runs the grading path without a model: it feeds the
// labels back as the findings, so recall must be 100% with no finding on a
// human case. Anything else means the harness is broken.
func printClarityOracle(w io.Writer, cases []Case, labels map[string][]label, reps int) error {
	arm := Arm{ID: "oracle", Model: "none", Notes: "labels fed back as findings"}
	var rows []ClarityRow
	for rep := range reps {
		for _, c := range cases {
			var answer clarityAnswer
			for _, l := range labels[c.ID] {
				answer.Findings = append(answer.Findings, judge.ClarityFinding{
					Kind: l.Kind, Quote: l.Quote, Plainer: l.Plainer,
				})
			}
			rows = append(rows, clarityRow(
				job{c: c, arm: arm, rep: rep},
				callRecord[clarityAnswer]{Answer: answer, Model: arm.Model},
				labels[c.ID],
			))
		}
	}
	writeClaritySummary(w, runMeta{RunID: "synthetic", Arms: []Arm{arm}, Reps: reps}, cases, rows, nil)
	return nil
}
