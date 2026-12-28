package voice

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/rules"
)

const casesDir = "../../evals/judge/cases/"

func specOf(t *testing.T, p rules.Profile) rules.ProfileSpec {
	t.Helper()
	spec, ok := p.Spec()
	if !ok {
		t.Fatalf("no profile %q", p)
	}
	return spec
}

// wholeTextFindings returns what a run with spec adds to the findings of a
// run without a profile.
func wholeTextFindings(t *testing.T, text string, spec rules.ProfileSpec) []StatFinding {
	t.Helper()
	got, _ := CheckText(text, spec)
	base := DetectStatistical(text)
	if len(got) < len(base) || !slices.Equal(got[:len(base)], base) {
		t.Fatalf("%s findings = %+v, want them to start with those of no profile: %+v",
			spec.Name, got, base)
	}
	return got[len(base):]
}

// words returns one sentence of n words.
func words(n int) string {
	return strings.TrimSpace(strings.Repeat("word ", n)) + "."
}

// sentences returns one sentence for each length, on one line.
func sentences(lengths ...int) string {
	out := make([]string, 0, len(lengths))
	for _, n := range lengths {
		out = append(out, words(n))
	}
	return strings.Join(out, " ")
}

// fired is the part of a finding the tests pin.
type fired struct {
	id    string
	value float64
}

func firedOf(fs []StatFinding) []fired {
	var out []fired
	for _, f := range fs {
		out = append(out, fired{f.RuleID, f.Value})
	}
	return out
}

// TestBlogProfileOnRealPosts pins what the blog checks measure on two real
// posts: one with many headings and short sentences, one of plain paragraphs
// with long sentences.
func TestBlogProfileOnRealPosts(t *testing.T) {
	tests := []struct {
		path                  string
		words, sentences, p90 int
		mean, headingsPer1000 float64
		want                  []fired
	}{
		{
			path: structuredPost, words: 980, sentences: 78, p90: 20,
			mean: 12.56, headingsPer1000: 7.14,
			want: []fired{
				{"Humanizer.HeadingRate", 7.14},
			},
		},
		{
			path: plainPost, words: 912, sentences: 37, p90: 40, mean: 24.65,
			want: []fired{
				{"Humanizer.MeanSentenceLength", 24.65},
				{"Humanizer.LongSentenceShare", 40},
			},
		},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.path), func(t *testing.T) {
			text := readFixture(t, tt.path)
			_, p := CheckText(text, specOf(t, rules.ProfileBlog))
			if p.WordCount != tt.words || p.SentenceCount != tt.sentences ||
				p.SentenceLengthP90 != tt.p90 || round2(p.SentenceLengthMean) != tt.mean ||
				round2(p.Layout.HeadingsPer1000Words) != tt.headingsPer1000 {
				t.Errorf("profile = %+v, layout = %+v; want %+v", p, *p.Layout, tt)
			}
			got := wholeTextFindings(t, text, specOf(t, rules.ProfileBlog))
			if !slices.Equal(firedOf(got), tt.want) {
				t.Errorf("findings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestWholeTextOnEvalCases runs the checks over texts of the judge eval that
// carry the property each one looks for.
func TestWholeTextOnEvalCases(t *testing.T) {
	tests := []struct {
		file    string
		profile rules.Profile
		want    []fired
	}{
		{
			// A README section by a human, under a question. It ends in a list, so
			// the short sentence that closes the last item is no section ending.
			file: "human-ripgrep-why-not.md", profile: rules.ProfileBlog,
			want: []fired{
				{"Humanizer.QuestionHeading", 1},
			},
		},
		{
			// A changelog is all headings and list lines: no prose to measure.
			file: "hard-human-terse-changelog.md", profile: rules.ProfileBlog,
		},
		{
			file: "ai-code-review-reply.md", profile: rules.ProfileMessage,
			want: []fired{{"Humanizer.WordBudget", 130}},
		},
		{
			file: "ai-slack-status.md", profile: rules.ProfileMessage,
			want: []fired{
				{"Humanizer.WordBudget", 214},
				{"Humanizer.MarkupInMessage", 6},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			text := readFixture(t, casesDir+tt.file)
			got := firedOf(wholeTextFindings(t, text, specOf(t, tt.profile)))
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestWholeTextBoundaries takes each limit from the profile table: a text at
// the limit is quiet and one step over it fires, with the measured value and
// the limit in the message.
func TestWholeTextBoundaries(t *testing.T) {
	blog, message := specOf(t, rules.ProfileBlog), specOf(t, rules.ProfileMessage)
	mean, p90 := blog.Whole.SentenceMean, blog.Whole.SentenceP90
	ending, budget := blog.Whole.ShortEnding, message.Whole.Words
	rate := blog.Whole.HeadingsPer1000

	// lengths is n sentences of size words.
	lengths := func(n, size int) []int { return slices.Repeat([]int{size}, n) }
	// tail is ten sentences, two of them long, so the long length is the 90th
	// percentile.
	tail := func(long int) string { return sentences(append(lengths(8, 4), long, long)...) }
	// headed is n headings over prose of total words.
	headed := func(n, total int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "## Part %d\n\n", i+1)
		}
		return b.String() + sentences(lengths(total/10, 10)...)
	}
	tests := []struct {
		name      string
		id        string
		severity  string
		spec      rules.ProfileSpec
		at, over  string
		value     float64
		threshold int
	}{
		{
			name: "mean sentence length", id: "Humanizer.MeanSentenceLength", severity: "warning",
			spec: blog, threshold: mean, value: float64(mean) + 0.1,
			at:   sentences(lengths(10, mean)...),
			over: sentences(append(lengths(9, mean), mean+1)...),
		},
		{
			name: "long-sentence share", id: "Humanizer.LongSentenceShare", severity: "warning",
			spec: blog, threshold: p90, value: float64(p90) + 1,
			at: tail(p90), over: tail(p90 + 1),
		},
		{
			name: "heading rate", id: "Humanizer.HeadingRate", severity: "suggestion",
			spec: blog, threshold: rate, value: float64(rate) + 1,
			at: headed(rate, 1000), over: headed(rate+1, 1000),
		},
		{
			name: "question heading", id: "Humanizer.QuestionHeading", severity: "suggestion",
			spec: blog, value: 1,
			at: "# Why?\n\n## Why it broke\n\nIt did.", over: "## Why did it break? ##\n\nIt did.",
		},
		{
			name: "short section ending", id: "Humanizer.ShortSectionEnding", severity: "suggestion",
			spec: blog, threshold: ending, value: float64(ending),
			at:   "## Part\n\n" + sentences(12, ending+1),
			over: "## Part\n\n" + sentences(12, ending),
		},
		{
			name: "word budget", id: "Humanizer.WordBudget", severity: "warning",
			spec: message, threshold: budget, value: float64(budget) + 1,
			at: sentences(budget-10, 10), over: sentences(budget-10, 11),
		},
		{
			name: "bold in a message", id: "Humanizer.MarkupInMessage", severity: "suggestion",
			spec: message, value: 1,
			at: "It is *really* done, see `a**b**c`.", over: "It is **done**.",
		},
		{
			name: "a title in a message", id: "Humanizer.MarkupInMessage", severity: "suggestion",
			spec: message, value: 1,
			at: "#1 is done.", over: "# Status\n\nIt is done.",
		},
		{
			name: "underscore bold", id: "Humanizer.MarkupInMessage", severity: "suggestion",
			spec: message, value: 1,
			at: "It is _really_ done, see a__b__c and `__init__`.", over: "It is __done__.",
		},
		{
			name: "a setext title", id: "Humanizer.MarkupInMessage", severity: "suggestion",
			spec: message, value: 1,
			at: "Status\n\n======\n\nIt is done.", over: "Status\n======\n\nIt is done.",
		},
		{
			name: "a setext question heading", id: "Humanizer.QuestionHeading", severity: "suggestion",
			spec: blog, value: 1,
			at:   "Why did it break?\n\n---\n\nIt did.",
			over: "Why did it break?\n-----------------\n\nIt did.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := findRule(wholeTextFindings(t, tt.at, tt.spec), tt.id); ok {
				t.Errorf("at the limit: %+v, want no finding", got)
			}
			got, ok := findRule(wholeTextFindings(t, tt.over, tt.spec), tt.id)
			if !ok {
				t.Fatalf("over the limit: no %s", tt.id)
			}
			if got.Severity != tt.severity || got.Value != tt.value ||
				got.Threshold != float64(tt.threshold) {
				t.Errorf("finding = %+v, want %s with value %v and threshold %d",
					got, tt.severity, tt.value, tt.threshold)
			}
			for _, want := range []string{fmt.Sprint(got.Value), fmt.Sprint(tt.threshold)} {
				if !strings.Contains(got.Message, want) {
					t.Errorf("message %q lacks the number %s", got.Message, want)
				}
			}
		})
	}
}

// TestWholeTextSampleGates keeps a text that is too short from being measured.
func TestWholeTextSampleGates(t *testing.T) {
	blog := specOf(t, rules.ProfileBlog)
	long := blog.Whole.SentenceP90 + 10
	tests := []struct {
		name string
		text string
		id   string
	}{
		{"one 40-word sentence", words(40), "Humanizer.MeanSentenceLength"},
		{
			"nine long sentences",
			sentences(slices.Repeat([]int{long}, minSentencesForLength-1)...),
			"Humanizer.MeanSentenceLength",
		},
		{
			"nine long sentences, p90",
			sentences(slices.Repeat([]int{long}, minSentencesForLength-1)...),
			"Humanizer.LongSentenceShare",
		},
		{
			"headings over a few words",
			"## One\n\n## Two\n\n" + sentences(slices.Repeat([]int{9}, 55)...),
			"Humanizer.HeadingRate",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := findRule(wholeTextFindings(t, tt.text, blog), tt.id); ok {
				t.Errorf("%+v, want no finding", got)
			}
		})
	}
}

func TestShortSectionEnding(t *testing.T) {
	const long = "This sentence is well over the limit for a section ending."
	const leadIn = "## One\n\n" + long + " It works.\n\n"
	const longPair = "## One\n\n" + long + " " + long + "\n\n"
	tests := []struct {
		name string
		text string
		want []string // a part of each message, in order
	}{
		{
			name: "a finding per section", text: "## One\n\n" + long + " It works.\n\n" +
				"### Two ###\n\n" + long + "\n\n## Three\n\n" + long + " Not bad!",
			want: []string{
				`"One" has a 2-word last sentence in its prose ("It works.")`,
				`"Three"`,
			},
		},
		{name: "an empty section", text: "## One\n\n## Two\n\n- a list\n- only\n"},
		{name: "a section of one sentence", text: "## One\n\nIt works."},
		{name: "text before the first heading", text: long + " It works.\n\n## One\n\n" + long},
		{name: "text under the title", text: "# Title\n\n" + long + " It works."},
		{name: "a title ends the section", text: "## One\n\n" + long + "\n\n# Part two\n\nShort."},
		{
			name: "a paragraph below a list and code",
			text: "## One\n\n- " + long + "\n\n```\n" + long + "\n```\n" + long + " It works.\n",
			want: []string{`("It works.")`},
		},
		{
			name: "a paragraph below a wrapped list item",
			text: "## One\n\n- a list\n  that wraps\n\n" + long + " It works.",
			want: []string{`("It works.")`},
		},
		{name: "a list ends the section", text: leadIn + "- a list\n- only\n"},
		{
			name: "a list right below the text",
			text: "## One\n\n" + long + " It works.\n1. a list\n",
		},
		{name: "a wrapped list item", text: leadIn + "- a list\n  that wraps. It does.\n"},
		{name: "a paragraph in a list item", text: leadIn + "- a list\n\n  It wraps.\n"},
		{name: "a rule below a list", text: leadIn + "- a list\n\n---\n"},
		{name: "a table ends the section", text: leadIn + "| a | b |\n|---|---|\n| c | d |\n"},
		{name: "code ends the section", text: leadIn + "```\ncode\n```\n\n## Two\n"},
		{name: "a blockquote ends the section", text: leadIn + "> a quote\n"},
		{name: "an image ends the section", text: leadIn + "![a chart](chart.png)\n"},
		{name: "an HTML image ends the section", text: leadIn + "<img src=\"chart.png\">\n"},
		{name: "a numbered list with parentheses", text: longPair + "1) one item\n2) two\n"},
		{name: "a closing tag", text: longPair + "</details>\n"},
		{name: "a comment", text: longPair + "<!-- more -->\n"},
		{name: "a comment over three lines", text: longPair + "<!--\nIt works.\n-->\n"},
		{name: "a link definition", text: longPair + "[1]: https://example.com/foo\n"},
		{
			name: "a short ending above HTML and a definition",
			text: leadIn + "</details>\n\n<!-- more -->\n\n[1]: https://example.com/foo\n",
			want: []string{`("It works.")`},
		},
		{name: "an abbreviation", text: longPair + "Use a small tool for that, e.g. jq or yq.\n"},
		{name: "an abbreviation in parentheses", text: longPair + "Use a small tool (i.e. jq)."},
		{
			name: "an abbreviation at a line end",
			text: longPair + "Weigh the small tool vs.\nthe big one.",
		},
		{name: "one sentence with an abbreviation", text: "## One\n\nUse a tool, e.g. jq.\n"},
		{
			name: "a short ending with an abbreviation", text: longPair + "Use jq, yq, etc. there.",
			want: []string{`5-word last sentence in its prose ("Use jq, yq, etc. there.")`},
		},
		{
			name: "an abbreviation ends the paragraph",
			text: "## One\n\n" + long + " It reads logs, traces, etc.\n\nIt works.",
			want: []string{`("It works.")`},
		},
		{
			name: "a rule under the text", text: "## One\n\n" + long + " It works.\n\n---\n",
			want: []string{`("It works.")`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []StatFinding
			for _, f := range wholeTextFindings(t, tt.text, specOf(t, rules.ProfileBlog)) {
				if f.RuleID == "Humanizer.ShortSectionEnding" {
					got = append(got, f)
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("findings = %+v, want %d", got, len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.Contains(got[i].Message, want) {
					t.Errorf("message %q lacks %q", got[i].Message, want)
				}
			}
		})
	}
}

// TestWordBudgetCountsWhatAReaderReads checks that the words outside the prose
// use up the budget of a message.
func TestWordBudgetCountsWhatAReaderReads(t *testing.T) {
	message := specOf(t, rules.ProfileMessage)
	budget := message.Whole.Words
	bullets := func(n int) string { return strings.Repeat("- one two three four five\n", n/5) }
	tests := []struct {
		name string
		text string
		want int // the counted words, 0 for no finding
	}{
		{name: "bullets over the budget", text: bullets(budget + 5), want: budget + 5},
		{name: "bullets at the budget", text: bullets(budget)},
		{name: "bullets under the budget", text: bullets(budget - 5)},
		{
			name: "every kind of line", want: budget + 8,
			text: "## A heading\n\nSome prose.\n\n| a | b |\n|---|---|\n\n> a quote\n\n" + bullets(
				budget,
			),
		},
		{name: "a list number is not a word", text: "1. one\n" + bullets(budget-5)},
		{name: "an image is not read", text: "![a diagram](a.png)\n\n" + bullets(budget)},
		{
			name: "eight links of four words", want: budget + 2,
			text: strings.Repeat("- See [the change]("+
				"https://github.com/example/repo/blob/main/internal/rules/profile.go) now\n", 8) +
				bullets(budget-30),
		},
		{
			name: "links count as their text", want: budget + 6,
			text: "See [the `x`\nchange](https://a.example/b_(c)/d \"The title\") or [this][pr-1].\n\n" +
				"[![build badge](https://a.example/b.svg)](https://a.example)\n\n" + bullets(
				budget,
			),
		},
		{
			name: "a URL is one word", want: budget + 3,
			text: "https://a.example/b/c-d?e=f\n<https://a.example/b> www.a.example/b.\n\n" +
				bullets(budget),
		},
		{
			name: "what does not show",
			text: "[1]: https://a.example/b/c\n\n<!-- a comment -->\n\n<details open>\n\n" +
				"<!--\nover two\nlines\n-->\n\n</details>\n\n" + bullets(budget),
		},
		{
			name: "a label and a wrapped item show", want: budget + 6,
			text: "<summary>The label</summary>\n\n" + bullets(
				budget,
			) + "  that wraps<br>over\n  lines.\n",
		},
		{
			name: "tags in code show", want: budget + 3,
			text: "Run `cd <path>`.\n\n" + bullets(budget),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := findRule(wholeTextFindings(t, tt.text, message), "Humanizer.WordBudget")
			if ok != (tt.want > 0) || got.Value != float64(tt.want) {
				t.Fatalf("finding = %+v, want %d counted words", got, tt.want)
			}
			numbers := fmt.Sprintf(
				"%d words, lists and headings included; the budget is %d",
				tt.want,
				budget,
			)
			if ok && !strings.Contains(got.Message, numbers) {
				t.Errorf("message %q lacks %q", got.Message, numbers)
			}
		})
	}
}

// TestWrappedListIsNotProse compares a list whose items wrap with the same
// list on single lines: both leave only the short sentences to measure.
func TestWrappedListIsNotProse(t *testing.T) {
	blog := specOf(t, rules.ProfileBlog)
	for name, br := range map[string]string{"wrapped": "\n  ", "lazily wrapped": "\n", "unwrapped": " "} {
		t.Run(name, func(t *testing.T) {
			item := "- one item" + br + strings.TrimSuffix(words(26), ".") + "\n"
			text := sentences(slices.Repeat([]int{3}, 12)...) + "\n\n" + strings.Repeat(item, 12)
			if got := wholeTextFindings(t, text, blog); len(got) != 0 {
				t.Errorf("findings = %+v, want none", got)
			}
			if p := ComputeMarkdown(text); p.SentenceLengthMean != 3 ||
				p.Layout.ListLineCount != 12 {
				t.Errorf("mean = %v, list lines = %d; want 3 and 12",
					p.SentenceLengthMean, p.Layout.ListLineCount)
			}
		})
	}
}

// TestProfileRunReadsMarkdown keeps frontmatter and code out of the prose of a
// profile run, and out of its word budget.
func TestProfileRunReadsMarkdown(t *testing.T) {
	message := specOf(t, rules.ProfileMessage)
	text := "---\ntitle: " + words(200) + "\n---\nThe log is below.\n\n```\n# **not** markup\n" +
		words(200) + "\n```\n"
	findings, p := CheckText(text, message)
	if p.WordCount != 4 || p.Layout == nil {
		t.Errorf("word count = %d, layout = %v; want the 4 prose words and a layout",
			p.WordCount, p.Layout)
	}
	for _, id := range []string{"Humanizer.WordBudget", "Humanizer.MarkupInMessage"} {
		if hasRule(findings, id) {
			t.Errorf("%s fired on frontmatter or code: %+v", id, findings)
		}
	}
}

// TestCheckTextWithoutProfile pins the run without a profile to the checks
// and the voice profile it had before profiles existed.
func TestCheckTextWithoutProfile(t *testing.T) {
	text := readFixture(t, structuredPost)
	findings, p := CheckText(text, rules.ProfileSpec{})
	if !slices.Equal(findings, DetectStatistical(text)) || !reflect.DeepEqual(p, Compute(text)) {
		t.Errorf("findings = %+v, profile = %+v; want the plain ones", findings, p)
	}
}

// TestProfilesWithoutWholeTextLimits checks that doc and pr add no check, on
// texts that trip every check of the other two.
func TestProfilesWithoutWholeTextLimits(t *testing.T) {
	for _, p := range []rules.Profile{rules.ProfileDoc, rules.ProfilePR} {
		for _, file := range []string{
			structuredPost, plainPost,
			casesDir + "human-ripgrep-why-not.md", casesDir + "ai-slack-status.md",
		} {
			if got := wholeTextFindings(t, readFixture(t, file), specOf(t, p)); len(got) != 0 {
				t.Errorf("%s on %s adds %+v, want nothing", p, filepath.Base(file), got)
			}
		}
	}
}
