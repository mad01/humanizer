package voice

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mad01/humanizer/internal/rules"
)

// Sample gates of the whole-text checks. The limits themselves belong to the
// profile (rules.WholeTextLimits). A check without a gate here counts things
// that are there or not, at any length of text.
const (
	// minSentencesForLength keeps a short text from being judged on one long
	// sentence. Under ten sentences the 90th percentile is the longest one.
	minSentencesForLength = 10
	// minWordsForHeadingRate is long enough that one heading stays under any
	// rate of two or more per 1000 words.
	minWordsForHeadingRate = 500
	// minSentencesForEnding is what a section needs to have an ending: its
	// only sentence is the whole section.
	minSentencesForEnding = 2
)

// CheckText runs the statistical checks on text and returns the findings with
// the voice profile of the text. The zero spec is a run without a profile.
//
// With a text-type profile it adds the whole-text checks the profile has
// limits for. They read text as markdown, and so does the voice profile then:
// frontmatter, fenced code and layout lines are not prose. The checks of
// DetectStatistical read the text as it is, so a profile does not change what
// they report.
func CheckText(text string, spec rules.ProfileSpec) ([]StatFinding, Profile) {
	findings := DetectStatistical(text)
	if spec.Name == "" {
		return findings, Compute(text)
	}
	doc := readMarkdown(text)
	w := wholeText{doc: doc, profile: doc.profile(), spec: spec}
	return append(findings, w.findings()...), w.profile
}

// wholeText is one markdown text and the limits it is checked against.
type wholeText struct {
	doc     markdownDoc
	profile Profile
	spec    rules.ProfileSpec
}

// wholeTextCheck is one check that only some profiles run.
type wholeTextCheck struct {
	ruleID string
	// limited reports whether a profile with these limits runs the check.
	limited func(rules.WholeTextLimits) bool
	run     func(wholeText) []StatFinding
}

// profileNames names the profiles that run the check.
func (c wholeTextCheck) profileNames() string {
	var names []string
	for _, s := range rules.Profiles(rules.KindText) {
		if c.limited(s.Whole) {
			names = append(names, string(s.Name))
		}
	}
	return strings.Join(names, " or ")
}

// wholeTextChecks is every whole-text check, in the order they report.
var wholeTextChecks = []wholeTextCheck{
	{
		ruleID:  "Humanizer.MeanSentenceLength",
		limited: func(l rules.WholeTextLimits) bool { return l.SentenceMean > 0 },
		run:     wholeText.meanSentenceLength,
	},
	{
		ruleID:  "Humanizer.LongSentenceShare",
		limited: func(l rules.WholeTextLimits) bool { return l.SentenceP90 > 0 },
		run:     wholeText.longSentenceShare,
	},
	{
		ruleID:  "Humanizer.HeadingRate",
		limited: func(l rules.WholeTextLimits) bool { return l.HeadingsPer1000 > 0 },
		run:     wholeText.headingRate,
	},
	{
		ruleID:  "Humanizer.QuestionHeading",
		limited: func(l rules.WholeTextLimits) bool { return l.NoQuestionHeadings },
		run:     wholeText.questionHeadings,
	},
	{
		ruleID:  "Humanizer.ShortSectionEnding",
		limited: func(l rules.WholeTextLimits) bool { return l.ShortEnding > 0 },
		run:     wholeText.shortSectionEndings,
	},
	{
		ruleID:  "Humanizer.WordBudget",
		limited: func(l rules.WholeTextLimits) bool { return l.Words > 0 },
		run:     wholeText.wordBudget,
	},
	{
		ruleID:  "Humanizer.MarkupInMessage",
		limited: func(l rules.WholeTextLimits) bool { return l.NoMarkup },
		run:     wholeText.markup,
	},
}

// findings runs every check the profile has a limit for.
func (w wholeText) findings() []StatFinding {
	var out []StatFinding
	for _, c := range wholeTextChecks {
		if !c.limited(w.spec.Whole) {
			continue
		}
		for _, f := range c.run(w) {
			f.RuleID = c.ruleID
			out = append(out, f)
		}
	}
	return out
}

func (w wholeText) meanSentenceLength() []StatFinding {
	mean, limit := w.profile.SentenceLengthMean, w.spec.Whole.SentenceMean
	if w.profile.SentenceCount < minSentencesForLength || mean <= float64(limit) {
		return nil
	}
	return []StatFinding{{
		Name:      "Mean sentence length",
		Category:  "clarity",
		Severity:  "warning",
		Metric:    "sentence_length_mean",
		Value:     round2(mean),
		Threshold: float64(limit),
		Message: fmt.Sprintf(
			"The mean sentence length is %.2f words over %d sentences; the %s profile allows %d. Split the longest sentences.",
			mean,
			w.profile.SentenceCount,
			w.spec.Name,
			limit,
		),
	}}
}

func (w wholeText) longSentenceShare() []StatFinding {
	p90, limit := w.profile.SentenceLengthP90, w.spec.Whole.SentenceP90
	if w.profile.SentenceCount < minSentencesForLength || p90 <= limit {
		return nil
	}
	return []StatFinding{{
		Name:      "Long-sentence share",
		Category:  "clarity",
		Severity:  "warning",
		Metric:    "sentence_length_p90",
		Value:     float64(p90),
		Threshold: float64(limit),
		Message: fmt.Sprintf(
			"The 90th percentile of sentence length is %d words over %d sentences; the %s profile allows %d. Split the longest sentences.",
			p90,
			w.profile.SentenceCount,
			w.spec.Name,
			limit,
		),
	}}
}

func (w wholeText) headingRate() []StatFinding {
	rate, limit := w.profile.Layout.HeadingsPer1000Words, w.spec.Whole.HeadingsPer1000
	if w.profile.WordCount < minWordsForHeadingRate || rate <= float64(limit) {
		return nil
	}
	return []StatFinding{{
		Name:      "Heading rate",
		Category:  "style",
		Severity:  "suggestion",
		Metric:    "headings_per_1000_words",
		Value:     round2(rate),
		Threshold: float64(limit),
		Message: fmt.Sprintf(
			"%d headings across %d prose words is %.2f per 1000; the %s profile allows %d. Cut or merge headings.",
			w.profile.Layout.HeadingCount,
			w.profile.WordCount,
			rate,
			w.spec.Name,
			limit,
		),
	}}
}

func (w wholeText) questionHeadings() []StatFinding {
	var quoted []string
	for _, s := range w.doc.sections {
		if !s.isTitle() && s.isQuestion() {
			quoted = append(quoted, fmt.Sprintf("%q", s.heading))
		}
	}
	if len(quoted) == 0 {
		return nil
	}
	return []StatFinding{{
		Name:      "Question heading",
		Category:  "style",
		Severity:  "suggestion",
		Metric:    "question_heading_count",
		Value:     float64(len(quoted)),
		Threshold: 0,
		Message: fmt.Sprintf(
			"Headings phrased as a question: %d (%s); the %s profile allows 0. Say what the section tells the reader.",
			len(quoted),
			strings.Join(quoted, ", "),
			w.spec.Name,
		),
	}}
}

// shortSectionEndings looks only at sections that end in a paragraph. The last
// sentence above a closing list, table or code block leads in to it.
func (w wholeText) shortSectionEndings() []StatFinding {
	var out []StatFinding
	for _, s := range w.doc.sections {
		if s.isTitle() || !s.endsInProse {
			continue
		}
		last, words, sentences := lastSentence(s.prose)
		if sentences < minSentencesForEnding || words > w.spec.Whole.ShortEnding {
			continue
		}
		out = append(out, StatFinding{
			Name:      "Short section ending",
			Category:  "style",
			Severity:  "suggestion",
			Metric:    "section_last_sentence_words",
			Value:     float64(words),
			Threshold: float64(w.spec.Whole.ShortEnding),
			Message: fmt.Sprintf(
				"The section %q has a %d-word last sentence in its prose (%q); the %s profile flags %d or fewer. Cut it, or join it to the sentence before.",
				s.heading,
				words,
				last,
				w.spec.Name,
				w.spec.Whole.ShortEnding,
			),
		})
	}
	return out
}

// reAbbreviation matches an abbreviation inside a paragraph and captures the
// text around its last period. A blank line after it ends the sentence.
var reAbbreviation = regexp.MustCompile(`(?i)\b(e\.g|i\.e|etc|vs)\.([ \t]+|[ \t]*\n[ \t]*)(\S)`)

// inertPeriod stands in for the period of an abbreviation: a character that
// looks like one and that splitSentences does not split on.
const inertPeriod = "\u2024"

// lastSentence returns the last sentence of prose, its word count, and how
// many sentences there are. Like the voice profile's sentence lengths, it
// skips a sentence without a word, such as a "---" line. Unlike them, it reads
// on after "e.g.", "i.e.", "etc." and "vs.".
func lastSentence(prose string) (last string, words, sentences int) {
	prose = reAbbreviation.ReplaceAllString(prose, "${1}"+inertPeriod+"${2}${3}")
	for _, s := range splitSentences(prose) {
		if n := len(tokenizeWords(s)); n > 0 {
			last, words = strings.Join(strings.Fields(s), " "), n
			sentences++
		}
	}
	return strings.ReplaceAll(last, inertPeriod, "."), words, sentences
}

// wordBudget counts every word a reader reads, so lists and headings use up
// the budget too. The other checks count prose words.
func (w wholeText) wordBudget() []StatFinding {
	words, limit := w.doc.readWords, w.spec.Whole.Words
	if words <= limit {
		return nil
	}
	return []StatFinding{{
		Name:      "Word budget",
		Category:  "clarity",
		Severity:  "warning",
		Metric:    "read_word_count",
		Value:     float64(words),
		Threshold: float64(limit),
		Message: fmt.Sprintf(
			"The text has %d words, lists and headings included; the budget is %d. Cut what the reader does not need.",
			words,
			limit,
		),
	}}
}

func (w wholeText) markup() []StatFinding {
	headings, bold := len(w.doc.sections), w.doc.boldCount
	if headings+bold == 0 {
		return nil
	}
	return []StatFinding{{
		Name:      "Markup in a message",
		Category:  "style",
		Severity:  "suggestion",
		Metric:    "heading_and_bold_count",
		Value:     float64(headings + bold),
		Threshold: 0,
		Message: fmt.Sprintf(
			"Headings: %d, bold spans: %d; the %s profile allows 0. Write plain sentences and put the main point first.",
			headings,
			bold,
			w.spec.Name,
		),
	}}
}
