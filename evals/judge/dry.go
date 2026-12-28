package main

import (
	"cmp"
	"fmt"
	"io"
	"math"
	"unicode/utf8"
)

// What -dry estimates tokens from: the means of the haiku55 arm in the run
// of 2026-10-09 (results/2026-10-09-rubric-v2.md). A clarity call writes
// about 1,000 tokens (results/2026-12-28-clarity-tuned.md), so its estimate
// is a little high.
const (
	// charsPerToken is 9,791 characters of prompt and mean passage over
	// 3,298 input tokens. Haiku 4.5 needs fewer tokens for the same text,
	// so its estimate is high.
	charsPerToken = 2.97
	// outputTokensPerCall counts the thinking tokens too.
	outputTokensPerCall = 1208
)

// printDry prints what the run o asks for would send and about what it
// would cost, without selecting a backend: it needs no key and makes no
// call.
func printDry(w io.Writer, prompt, defaultArms string, o runOptions, cases []Case) error {
	arms, err := selectArms(cmp.Or(o.armIDs, defaultArms))
	if err != nil {
		return err
	}
	if err := checkBatchFlags(o); err != nil {
		return err
	}
	perRep := 0
	for _, c := range cases {
		perRep += estimateTokens(prompt) + estimateTokens(c.Text)
	}
	in, out := perRep*o.reps, len(cases)*o.reps*outputTokensPerCall
	fmt.Fprintf(w, "dry run, no call made: %d cases, %d reps, %d arms, %d calls\n",
		len(cases), o.reps, len(arms), len(cases)*o.reps*len(arms))
	total := 0.0
	for _, arm := range arms {
		cost := costUSD(arm.Model, in, out)
		total += cost
		fmt.Fprintf(w, "%-12s %s: %d calls, about %d input and %d output tokens, about $%.3f\n",
			arm.ID, arm.Model, len(cases)*o.reps, in, out, cost)
	}
	fmt.Fprintf(w, "total: about $%.3f, before any retry\n", total)
	return nil
}

func estimateTokens(text string) int {
	return int(math.Ceil(float64(utf8.RuneCountInString(text)) / charsPerToken))
}
