package facts

import (
	"fmt"
	"slices"
	"testing"
)

// brief writes the changes as "kind value before->after", in report order.
func brief(changes []Change) []string {
	out := []string{}
	for _, c := range changes {
		out = append(out, fmt.Sprintf("%s %s %d->%d", c.Kind, c.Value, c.BeforeCount, c.AfterCount))
	}
	return out
}

func checkDiff(t *testing.T, diff Diff, missing, added []string) {
	t.Helper()
	if got := brief(diff.Missing); !slices.Equal(got, missing) {
		t.Errorf("missing = %q, want %q", got, missing)
	}
	if got := brief(diff.Added); !slices.Equal(got, added) {
		t.Errorf("added = %q, want %q", got, added)
	}
	if diff.Summary.Missing != len(diff.Missing) || diff.Summary.Added != len(diff.Added) {
		t.Errorf("summary = %+v, want %d missing and %d added",
			diff.Summary, len(diff.Missing), len(diff.Added))
	}
}

// diffTest is one rewrite and the changes it must report, as brief writes
// them.
type diffTest struct {
	name          string
	before, after string
	missing       []string
	added         []string
}

func runDiffTests(t *testing.T, tests []diffTest) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkDiff(t, Compare(tt.before, tt.after), tt.missing, tt.added)
		})
	}
}

func TestCompareNumbers(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "integer changed",
			before:  "The run took 40 steps.",
			after:   "The run took 50 steps.",
			missing: []string{"number 40 1->0"},
			added:   []string{"number 50 0->1"},
		},
		{
			name:    "decimal changed",
			before:  "The mean is 12.56 words.",
			after:   "The mean is 12.65 words.",
			missing: []string{"number 12.56 1->0"},
			added:   []string{"number 12.65 0->1"},
		},
		{name: "thousands separator", before: "It has 1,000 users.", after: "It has 1000 users."},
		{name: "word to digit", before: "We ran three tests.", after: "We ran 3 tests."},
		{name: "digit to word", before: "We ran 12 tests.", after: "Twelve tests ran."},
		{name: "one and zero", before: "1 file, 0 errors.", after: "One file and zero errors."},
		{
			name:    "number word changed",
			before:  "There are two changes.",
			after:   "There are four changes.",
			missing: []string{"number two 1->0"},
			added:   []string{"number four 0->1"},
		},
		{name: "one is no fact", before: "It is one of the reasons.", after: "It is a reason."},
		{name: "ordinal", before: "It is the 10th release.", after: "It is the tenth release."},
		{
			name:    "percentage lost",
			before:  "It got 5% faster.",
			after:   "It got faster.",
			missing: []string{"number 5% 1->0"},
		},
		{name: "percent sign to word", before: "It got 5% faster.", after: "It got 5 percent faster."},
		{name: "unit spelling", before: "It waits 10 ms.", after: "It waits 10 milliseconds."},
		{
			name:    "unit changed",
			before:  "It waits 10 ms.",
			after:   "It waits 10 s.",
			missing: []string{"number 10 ms 1->0"},
			added:   []string{"number 10 s 0->1"},
		},
		{name: "scale", before: "It has 200 rows, 5k users.", after: "Two hundred rows, 5,000 users."},
		{
			name:    "scale added",
			before:  "It has 3 users.",
			after:   "It has three hundred users.",
			missing: []string{"number 3 1->0"},
			added:   []string{"number three hundred 0->1"},
		},
		{name: "hyphenated unit", before: "a three-day trip", after: "a trip of 3 days"},
		{
			name:    "currency",
			before:  "It costs $1,200 a year.",
			after:   "It costs €1,200 a year.",
			missing: []string{"number $1,200 1->0"},
			added:   []string{"number €1,200 0->1"},
		},
		{name: "currency word", before: "It costs $5.", after: "It costs 5 dollars."},
		{
			name:    "version",
			before:  "Use vale 3.33.2 here.",
			after:   "Use vale 3.33.1 here.",
			missing: []string{"number 3.33.2 1->0"},
			added:   []string{"number 3.33.1 0->1"},
		},
		{name: "version prefix", before: "Since v1.2 it works.", after: "Since version 1.2 it works."},
		{name: "range spelling", before: "It takes 5–10 ms.", after: "It takes 5 ms to 10 ms."},
		{name: "currency range", before: "It costs $10-20.", after: "It costs from $10 to $20."},
		{
			name:    "one end of a range",
			before:  "It takes 14 to 16 s.",
			after:   "It takes 14 to 18 s.",
			missing: []string{"number 16 s 1->0"},
			added:   []string{"number 18 s 0->1"},
		},
		{
			// The digits stood there before, so the 5 is not an added fact.
			name:    "minus sign",
			before:  "It was -5 degrees.",
			after:   "It was 5 degrees.",
			missing: []string{"number -5 1->0"},
		},
		{
			name:   "list numbers are layout",
			before: "1. Open it.\n2. Close it.\n",
			after:  "- Open it.\n- Close it.\n",
		},
		{name: "part of a longer number", before: "Use 1.9.", after: "Use 1.9.2.", missing: []string{
			"number 1.9 1->0",
		}, added: []string{"number 1.9.2 0->1"}},
	})
}

func TestCompareDates(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "ISO date changed",
			before:  "Released on 2026-12-28.",
			after:   "Released on 2026-12-29.",
			missing: []string{"date 2026-12-28 1->0"},
			added:   []string{"date 2026-12-29 0->1"},
		},
		{
			name:   "one date in four spellings",
			before: "2026-12-28, 28 December 2026.",
			after:  "Dec 28, 2026 and December 28th, 2026.",
		},
		{
			name:    "month and day",
			before:  "It opens Dec 28.",
			after:   "It opens Dec 18.",
			missing: []string{"date Dec 28 1->0"},
			added:   []string{"date Dec 18 0->1"},
		},
		{
			name:    "year dropped from a date",
			before:  "It opens 28 December 2026.",
			after:   "It opens 28 December.",
			missing: []string{"date 28 December 2026 1->0"},
		},
		{
			name:   "year added to a date",
			before: "It opens 28 December.",
			after:  "It opens 28 December 2026.",
			added:  []string{"date 28 December 2026 0->1"},
		},
		{
			name:    "year",
			before:  "The study is from 2024.",
			after:   "The study is from 2025.",
			missing: []string{"date 2024 1->0"},
			added:   []string{"date 2025 0->1"},
		},
		{name: "a number that reads as a year", before: "It has 2000 rows.", after: "It has 2,000 rows."},
		{
			name:    "a separator makes a number of a year",
			before:  "It has 2,000 rows.",
			after:   "It has rows.",
			missing: []string{"number 2,000 1->0"},
		},
		{
			name:    "month and year",
			before:  "It closed in March 2020.",
			after:   "It closed in May 2020.",
			missing: []string{"date March 2020 1->0"},
			added:   []string{"date May 2020 0->1"},
		},
		{
			name:    "clock time changed",
			before:  "It fails at 09:12 UTC.",
			after:   "It fails at 09:21 UTC.",
			missing: []string{"date 09:12 1->0"},
			added:   []string{"date 09:21 0->1"},
		},
		{name: "clock spelling", before: "Meet at 3 pm.", after: "Meet at 15:00."},
		{name: "clock periods", before: "Meet at 3:30 p.m. sharp.", after: "Meet at 3:30pm sharp."},
	})
}

func TestCompareURLsAndEmails(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "URL changed",
			before:  "See https://example.com/a/b for more.",
			after:   "See https://example.com/a for more.",
			missing: []string{"url https://example.com/a/b 1->0"},
			added:   []string{"url https://example.com/a 0->1"},
		},
		{
			name:   "link markup and punctuation",
			before: "See [the docs](https://example.com/x_(y)).",
			after:  "The docs are at <https://example.com/x_(y)>, or here.",
		},
		{
			name:    "query",
			before:  "Open https://example.com/?a=1.",
			after:   "Open https://example.com/?a=2.",
			missing: []string{"url https://example.com/?a=1 1->0"},
			added:   []string{"url https://example.com/?a=2 0->1"},
		},
		{
			name:    "email lost",
			before:  "Write to jane.doe@example.com today.",
			after:   "Write to us today.",
			missing: []string{"email jane.doe@example.com 1->0"},
		},
	})
}

func TestCompareCode(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "inline code changed",
			before:  "Run `make test` first.",
			after:   "Run `make tests` first.",
			missing: []string{"code make test 1->0"},
			added:   []string{"code make tests 0->1"},
		},
		{
			name:    "inline code extended",
			before:  "Run `git log` first.",
			after:   "Run `git log --oneline` first.",
			missing: []string{"code git log 1->0"},
			added:   []string{"code git log --oneline 0->1"},
		},
		{name: "backticks dropped", before: "The `janitor` runs.", after: "The janitor runs."},
		{name: "backticks added", before: "Edit go.mod by hand.", after: "Edit `go.mod` by hand."},
		{
			name:    "fenced block changed",
			before:  "Run it:\n\n```sh\nmake build\nmake test\n```\n",
			after:   "Run it:\n\n```sh\nmake build\n```\n",
			missing: []string{"code make build\nmake test 1->0"},
			added:   []string{"code make build 0->1"},
		},
		{
			name:   "fenced block moved out of a list",
			before: "- Run it:\n\n  ```sh\n  make build\n  make test\n  ```\n",
			after:  "Run it:\n\n```\nmake build\nmake test\n```\n",
		},
		{
			name:   "numbers and names in code belong to the code",
			before: "Run `sleep 5 && echo Docker` now.",
			after:  "Now run `sleep 5 && echo Docker`.",
		},
	})
}

func TestCompareQuotes(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "quote reworded",
			before:  `She said "we ship when it works" and left.`,
			after:   `She said "we ship once it works" and left.`,
			missing: []string{"quote we ship when it works 1->0"},
			added:   []string{"quote we ship once it works 0->1"},
		},
		{
			name:    "quote extended",
			before:  `She said "we ship when it works" and left.`,
			after:   `She said "we ship when it works for all" and left.`,
			missing: []string{"quote we ship when it works 1->0"},
			added:   []string{"quote we ship when it works for all 0->1"},
		},
		{
			name:   "curly marks, wrapping and the final comma",
			before: "\u201cWe don\u2019t ship\non Fridays,\u201d she said.",
			after:  `She said "We don't ship on Fridays."`,
		},
		{name: "short quote is a term", before: `the "big red button" here`, after: "the button here"},
		{
			name:    "inches open no quote",
			before:  `A 5" screen shows "all of the text at once" to you.`,
			after:   `A 5" screen shows all of it to you.`,
			missing: []string{"quote all of the text at once 1->0"},
		},
	})
}

func TestCompareNames(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "name changed",
			before:  "The proposal by Austin Clements won.",
			after:   "The proposal by Austin Clemens won.",
			missing: []string{"name Austin Clements 1->0"},
			added:   []string{"name Austin Clemens 0->1"},
		},
		{
			name:   "name moves to the start of a sentence",
			before: "The proposal came from Austin Clements.",
			after:  "Austin Clements wrote the proposal.",
		},
		{name: "sentence start is no name", before: "Yesterday it broke.", after: "It broke yesterday."},
		{
			name:    "name behind a function word",
			before:  "In Python this fails.",
			after:   "Here this fails.",
			missing: []string{"name Python 1->0"},
		},
		{
			name:   "title case in a heading and a label",
			before: "## Getting Started Quickly\n\n- **Real-Time Sync:** it syncs.\n",
			after:  "## How to start\n\n- It syncs.\n",
		},
		{
			name:    "a short name is not lost with a long one",
			before:  "Ask John Smith. Then Smith answers.",
			after:   "Then Smith answers.",
			missing: []string{"name John Smith 1->0"},
		},
		{
			name:    "identifier with an underscore",
			before:  "Call humanizer_detect on it.",
			after:   "Call humanizer_scan on it.",
			missing: []string{"name humanizer_detect 1->0"},
			added:   []string{"name humanizer_scan 0->1"},
		},
		{
			name:    "path",
			before:  "Look in internal/rules/vale.go for it.",
			after:   "Look in internal/rules/embed.go for it.",
			missing: []string{"name internal/rules/vale.go 1->0"},
			added:   []string{"name internal/rules/embed.go 0->1"},
		},
		{
			name:    "ticket",
			before:  "This fixes MAD-12 for good.",
			after:   "This fixes MAD-21 for good.",
			missing: []string{"name MAD-12 1->0"},
			added:   []string{"name MAD-21 0->1"},
		},
		{name: "identifier in a compound", before: "an S3-compatible store", after: "a store that speaks S3"},
		{name: "a choice is no path", before: "a read/write lock", after: "a lock to read and write"},
		{
			name:    "acronym",
			before:  "It speaks TLS only.",
			after:   "It speaks SSH only.",
			missing: []string{"name TLS 1->0"},
			added:   []string{"name SSH 0->1"},
		},
		{name: "acronym plural", before: "Two VMs run.", after: "Two of them run, each a VM."},
		{name: "stress is no acronym", before: "You must NOT do it.", after: "You must not do it."},
		{name: "emphasis", before: "the **Docker** Desktop app", after: "the Docker Desktop app"},
	})
}

func TestCompareCountsRepeats(t *testing.T) {
	runDiffTests(t, []diffTest{
		{
			name:    "twice to once",
			before:  "It takes 5 ms here and 5 ms there.",
			after:   "It takes 5 ms here and there.",
			missing: []string{"number 5 ms 2->1"},
		},
		{
			name:   "once to twice",
			before: "It takes 5 ms here and there.",
			after:  "It takes 5 ms here and 5 ms there.",
			added:  []string{"number 5 ms 1->2"},
		},
		{
			name:    "a name at the start of a sentence is a copy",
			before:  "Ask Alice. Alice knows. We trust Alice.",
			after:   "Ask Alice. We trust Alice.",
			missing: []string{"name Alice 3->2"},
		},
		{
			name:    "a fact in two spellings",
			before:  "It has 1,000 rows, so 1000 reads.",
			after:   "It has 1,000 rows.",
			missing: []string{"number 1,000 2->1"},
		},
	})
}

func TestCompareLineAndOrder(t *testing.T) {
	before := "Intro.\n\n```\nmake\n```\n\nIt takes 5 ms\nand `a\nb` too.\n\nAsk Bo in 2024.\n"
	diff := Compare(before, "Nothing.")
	want := []Change{
		{Kind: Code, Value: "make", BeforeCount: 1, Line: 3},
		{Kind: Number, Value: "5 ms", BeforeCount: 1, Line: 7},
		{Kind: Code, Value: "a b", BeforeCount: 1, Line: 8},
		{Kind: Date, Value: "2024", BeforeCount: 1, Line: 11},
		{Kind: Name, Value: "Bo", BeforeCount: 1, Line: 11},
	}
	if !slices.Equal(diff.Missing, want) {
		t.Errorf("missing = %+v, want %+v", diff.Missing, want)
	}
}

func TestCompareEmptyTexts(t *testing.T) {
	diff := Compare("", "")
	if diff.Missing == nil || diff.Added == nil {
		t.Error("a list is nil, so it would encode as null")
	}
	if diff.Summary != (Summary{}) {
		t.Errorf("summary = %+v, want zero", diff.Summary)
	}
}

// TestCompareScrubbedText holds the check to the tool's own scrub: removing
// invisible characters and exotic spaces changes no fact.
func TestCompareScrubbedText(t *testing.T) {
	before := "It takes 5\u00a0ms in Do\u200bcker."
	if diff := Compare(before, "It takes 5 ms in Docker."); len(diff.Missing)+len(diff.Added) > 0 {
		t.Errorf("diff = %+v, want nothing", diff)
	}
}

// FuzzCompareWithItself holds two properties on any input: Compare does not
// panic, and a text has no changes against itself.
func FuzzCompareWithItself(f *testing.F) {
	for _, seed := range []string{
		"Ask **Bo** at 3 p.m. on Dec 28, 2026: \"it takes 5 ms to run\".",
		"# A\n\n```go\nx := 1\n```\n\n1. See https://example.com/a_(b), `c d` and a.b@c.de.\n",
		"| A B | C |\n|---|---|\n| -5% | $1,000k |\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if diff := Compare(text, text); len(diff.Missing)+len(diff.Added) > 0 {
			t.Errorf("Compare(%q, same) = %+v, want no changes", text, diff)
		}
	})
}
