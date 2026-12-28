package voice

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/mad01/humanizer/internal/rules"
)

// StatFinding is a single statistical writing signal. Unlike a Vale
// Finding it has no line/column; the signal is a property of the whole
// sample, not a span. The fields it shares with a Vale Finding keep the
// same JSON names (docs/adr/0001).
type StatFinding struct {
	RuleID    string  `json:"rule_id"`
	Name      string  `json:"rule_name"`
	Category  string  `json:"category"`
	Severity  string  `json:"severity"`
	Metric    string  `json:"metric"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Message   string  `json:"message"`
}

// Statistical thresholds. Tuned to fire on robotic uniformity without
// punishing ordinary human prose. Each check also gates on a minimum
// sample size so short snippets don't produce noisy verdicts.
const (
	minSentencesForStdDev = 10
	stdDevFloor           = 4.0

	minWordsForContraction = 50
	contractionFloor       = 0.5

	minWordsForSemicolon = 500

	shortTextWordFloor = 15
	shortTextWordCeil  = 100

	// Long-text em-dash density picks up where ShortTextEmDash stops.
	// Both are house style checks, not signs of who wrote the text. The
	// ceiling leaves room for a rare dash in a long document, and a
	// two-hit minimum keeps a single stylistic dash from flagging.
	minWordsForEmDashDensity = shortTextWordCeil
	emDashDensityCeil        = 0.15 // per 100 words = 15 per 10k
	minEmDashCount           = 2

	minWordsForHeadings = 100
	headingsPerWords    = 100 // 1 heading per 100 words is the ceiling

	anaphoraRun = 3
)

var reHeading = regexp.MustCompile(`(?m)^#{1,6}\s+\S`)

// sampleRuleIDs are the rules DetectStatistical checks, whatever the profile.
var sampleRuleIDs = []string{
	"Humanizer.SentenceUniformity",
	"Humanizer.LowContractionRate",
	"Humanizer.SemicolonAbsence",
	"Humanizer.ShortTextEmDash",
	"Humanizer.EmDashDensity",
	"Humanizer.HeadingDensity",
	"Humanizer.AnaphoraAbuse",
}

// CheckRuleIDs rejects a rule filter that would pass a run with spec without
// ever checking it: an ID that is no statistical rule, or a whole-text rule
// that spec has no limit for.
func CheckRuleIDs(ids []string, spec rules.ProfileSpec) error {
	for _, id := range ids {
		if slices.Contains(sampleRuleIDs, id) {
			continue
		}
		i := slices.IndexFunc(
			wholeTextChecks,
			func(c wholeTextCheck) bool { return c.ruleID == id },
		)
		if i < 0 {
			return fmt.Errorf("voice: unknown statistical rule %q (want one of %s)",
				id, strings.Join(statisticalRuleIDs(), ", "))
		}
		if !wholeTextChecks[i].limited(spec.Whole) {
			return fmt.Errorf("voice: %s runs only with profile %s",
				id, wholeTextChecks[i].profileNames())
		}
	}
	return nil
}

// statisticalRuleIDs lists every rule a statistical run can report.
func statisticalRuleIDs() []string {
	ids := slices.Clone(sampleRuleIDs)
	for _, c := range wholeTextChecks {
		ids = append(ids, c.ruleID)
	}
	return ids
}

// Narrow returns the findings of the rules in ruleIDs at minSeverity or above.
// Without IDs it keeps every rule, and without a severity every level.
func Narrow(findings []StatFinding, ruleIDs []string, minSeverity string) []StatFinding {
	var out []StatFinding
	for _, f := range findings {
		if len(ruleIDs) > 0 && !slices.Contains(ruleIDs, f.RuleID) {
			continue
		}
		if rules.MeetsSeverity(f.Severity, minSeverity) {
			out = append(out, f)
		}
	}
	return out
}

// DetectStatistical runs every threshold check over a single text sample
// and returns the signals that tripped. Pure: no I/O, deterministic for a
// given input. Returns nil for blank text and when no check trips.
func DetectStatistical(text string) []StatFinding {
	var out []StatFinding
	if strings.TrimSpace(text) == "" {
		return out
	}
	p := Compute(text)

	// Robotic sentence-length uniformity.
	if p.SentenceCount >= minSentencesForStdDev && p.SentenceLengthStdDev < stdDevFloor {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.SentenceUniformity",
			Name:      "Sentence-length uniformity",
			Category:  "style",
			Severity:  "warning",
			Metric:    "sentence_length_stddev",
			Value:     round2(p.SentenceLengthStdDev),
			Threshold: stdDevFloor,
			Message: fmt.Sprintf(
				"Sentence length is robotically uniform (stddev %.1f over %d sentences, floor %.1f). Vary sentence length.",
				p.SentenceLengthStdDev,
				p.SentenceCount,
				stdDevFloor,
			),
		})
	}

	// Under-use of contractions in conversational-length text.
	if p.WordCount >= minWordsForContraction && p.ContractionRate < contractionFloor {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.LowContractionRate",
			Name:      "Low contraction rate",
			Category:  "language",
			Severity:  "suggestion",
			Metric:    "contraction_rate_per_100_words",
			Value:     round2(p.ContractionRate),
			Threshold: contractionFloor,
			Message: fmt.Sprintf(
				"Few or no contractions (%.2f per 100 words, floor %.2f). Informal text usually contracts ('it's', 'don't').",
				p.ContractionRate,
				contractionFloor,
			),
		})
	}

	// Long text with zero semicolons (uniform, list-like punctuation).
	if p.WordCount > minWordsForSemicolon && p.SemicolonDensity == 0 {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.SemicolonAbsence",
			Name:      "Semicolon absence",
			Category:  "style",
			Severity:  "suggestion",
			Metric:    "semicolon_density_per_100_words",
			Value:     0,
			Threshold: 0,
			Message: fmt.Sprintf(
				"No semicolons across %d words. Uniform punctuation can read machine-flattened.",
				p.WordCount,
			),
		})
	}

	// Both em-dash checks work on fenced-code-stripped text: the Vale span
	// rules skip fenced code blocks by default, so a code sample (git log
	// output, a YAML comment) inside a README fence must not count as
	// prose. The word count and em-dash count both come from that stripped
	// text, so the reported density is the count of real em-dashes over
	// the words that actually contain them, not Profile.EmDashDensity,
	// which also matches "--" and would count CLI flags like --branch as
	// em-dash substitutes.
	prose := stripFencedCode(text)
	proseWords := len(tokenizeWords(prose))
	emDashCount := strings.Count(prose, "—")
	emDashDensity := per100(emDashCount, proseWords)

	// Any em-dash in short text. The Vale EmDashOveruse rule flags each
	// em-dash span too; this whole-sample check keeps the signal when only
	// the statistical path runs. Both em-dash checks report at error, the
	// level the Vale rule uses.
	if proseWords >= shortTextWordFloor && proseWords < shortTextWordCeil && emDashDensity > 0 {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.ShortTextEmDash",
			Name:      "Em-dash in short text",
			Category:  "style",
			Severity:  "error",
			Metric:    "em_dash_density_per_100_words",
			Value:     round2(emDashDensity),
			Threshold: 0,
			Message: fmt.Sprintf(
				"Em-dash in a %d-word passage. House style avoids them in short text; use a comma, a colon, parentheses or a new sentence.",
				proseWords,
			),
		})
	}

	// Em-dash density in longer text.
	if proseWords >= minWordsForEmDashDensity &&
		emDashCount >= minEmDashCount && emDashDensity > emDashDensityCeil {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.EmDashDensity",
			Name:      "Em-dash density",
			Category:  "style",
			Severity:  "error",
			Metric:    "em_dash_density_per_100_words",
			Value:     round2(emDashDensity),
			Threshold: emDashDensityCeil,
			Message: fmt.Sprintf(
				"%d em-dashes across %d words (%.2f per 100 words, ceiling %.2f). House style keeps them rare; use a comma, a colon, parentheses or a new sentence.",
				emDashCount,
				proseWords,
				emDashDensity,
				emDashDensityCeil,
			),
		})
	}

	// Heading-heavy structure.
	if headings := len(reHeading.FindAllString(text, -1)); p.WordCount >= minWordsForHeadings &&
		headings*headingsPerWords > p.WordCount {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.HeadingDensity",
			Name:      "Heading density",
			Category:  "style",
			Severity:  "suggestion",
			Metric:    "headings_per_100_words",
			Value:     round2(float64(headings) * 100 / float64(p.WordCount)),
			Threshold: 1,
			Message: fmt.Sprintf(
				"%d headings across %d words. Over one heading per 100 words reads as LLM outline scaffolding.",
				headings,
				p.WordCount,
			),
		})
	}

	// Anaphora: 3+ consecutive sentences opening with the same word.
	if word, run := longestAnaphoraRun(text); run >= anaphoraRun {
		out = append(out, StatFinding{
			RuleID:    "Humanizer.AnaphoraAbuse",
			Name:      "Anaphora abuse",
			Category:  "language",
			Severity:  "warning",
			Metric:    "consecutive_sentence_repeat",
			Value:     float64(run),
			Threshold: anaphoraRun,
			Message: fmt.Sprintf(
				"%d consecutive sentences start with %q. Vary sentence openings.",
				run, word,
			),
		})
	}

	return out
}

// longestAnaphoraRun returns the longest run of consecutive sentences that
// begin with the same opening word, and that word. Single-letter openers
// (e.g. "A", "I") are ignored to avoid noise.
func longestAnaphoraRun(text string) (string, int) {
	sentences := splitSentences(text)
	bestWord, best := "", 0
	curWord, cur := "", 0
	for _, s := range sentences {
		first := firstWord(s)
		if first == "" || len(first) < 2 {
			curWord, cur = "", 0
			continue
		}
		if first == curWord {
			cur++
		} else {
			curWord, cur = first, 1
		}
		if cur > best {
			bestWord, best = curWord, cur
		}
	}
	return bestWord, best
}

func firstWord(s string) string {
	ws := tokenizeWords(s)
	if len(ws) == 0 {
		return ""
	}
	return ws[0]
}

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

// stripFencedCode removes fenced code blocks from text: any line whose
// trimmed content opens with three or more backticks or tildes starts a
// fence, dropped along with every line up to and including the matching
// close (same character, same or greater run length). Text outside fences
// passes through unchanged, so callers that never see a fence marker get
// back the original text. Matches the Vale span rules' default markdown
// scope, which skips fenced code the same way.
func stripFencedCode(text string) string {
	lines := strings.Split(text, "\n")
	fenced := fencedLines(lines)
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if !fenced[i] {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// fencedLines reports for each line whether it is part of a fenced code
// block, the fence lines included.
func fencedLines(lines []string) []bool {
	fenced := make([]bool, len(lines))
	var fenceChar byte
	var fenceLen int
	for i, line := range lines {
		ch, n, ok := fenceMarker(strings.TrimLeft(line, " \t"))
		switch {
		case fenceChar == 0 && ok:
			fenced[i] = true
			fenceChar, fenceLen = ch, n
		case fenceChar != 0:
			fenced[i] = true
			if ok && ch == fenceChar && n >= fenceLen {
				fenceChar, fenceLen = 0, 0
			}
		}
	}
	return fenced
}

// fenceMarker reports whether a trimmed line is a fence delimiter: three or
// more of the same backtick or tilde character.
func fenceMarker(trimmed string) (ch byte, n int, ok bool) {
	if trimmed == "" {
		return 0, 0, false
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return 0, 0, false
	}
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return c, n, true
}
