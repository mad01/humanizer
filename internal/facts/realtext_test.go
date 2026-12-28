package facts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	casesDir  = "../../evals/judge/cases"
	layoutDir = "../../testdata/layout"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// realTexts returns every judge case and both blog posts, by file name.
func realTexts(t *testing.T) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for _, dir := range []string{casesDir, layoutDir} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no texts in %s: %v", dir, err)
		}
		for _, path := range paths {
			texts[filepath.Base(path)] = readText(t, path)
		}
	}
	return texts
}

// edit replaces a passage that stands in the text exactly once.
type edit struct{ from, to string }

func applyEdits(t *testing.T, text string, edits []edit) string {
	t.Helper()
	for _, e := range edits {
		if n := strings.Count(text, e.from); n != 1 {
			t.Fatalf("%q stands %d times in the text, want once", e.from, n)
		}
		text = strings.Replace(text, e.from, e.to, 1)
	}
	return text
}

// TestCompareEditedRealTexts makes a rewrite of a real text by hand. It
// changes a few facts and some plain wording around them, and the check must
// report those facts and nothing else.
func TestCompareEditedRealTexts(t *testing.T) {
	tests := []struct {
		path           string
		facts          []edit // these change a fact
		wording        []edit // these change words only
		missing, added []string
	}{
		{
			path: filepath.Join(casesDir, "human-go-commit-copyn.md"),
			facts: []edit{
				{"by Russ Cox (2017-11-14)", "by Russ Cox (2017-11-15)"},
				{"“improve performance of CopyN”", "“improve the speed of CopyN”"},
				{"not allocating a 32kB buffer", "not allocating a buffer"},
			},
			wording: []edit{
				{
					"This code is subtle and easy to get wrong and the last thing we\nneed is",
					"The code is easy to get wrong. The last thing we want is",
				},
				{
					"This CL deletes the forked copy of copy and instead applies\nthe",
					"Instead of a forked copy of copy, which this CL deletes, it applies the",
				},
			},
			missing: []string{
				"date 2017-11-14 1->0",
				"quote improve performance of CopyN 1->0",
				"number 32kB 1->0",
			},
			added: []string{"date 2017-11-15 0->1", "quote improve the speed of CopyN 0->1"},
		},
		{
			path: filepath.Join(casesDir, "hard-human-terse-changelog.md"),
			facts: []edit{
				{"2.3.2 / 2018-07-12", "2.3.2 / 2018-07-21"},
				{"Fix race in zookeeper sd #4355", "Fix race in zookeeper sd"},
			},
			wording: []edit{
				{"Fix various tsdb bugs #4369", "Several tsdb bugs are gone #4369"},
				{"Better timeout handling in promql", "Promql handles timeouts better"},
				{"Avoid infinite loop on duplicate NaN", "No more endless loop on duplicate NaN"},
			},
			missing: []string{"date 2018-07-12 1->0", "number 4355 1->0"},
			added:   []string{"date 2018-07-21 0->1"},
		},
		{
			path: filepath.Join(layoutDir, "osv-scanner-vs-deps.md"),
			facts: []edit{
				{"published on 2026-11-09", "published on 2026-11-19"},
				{"about 6,900 lines of Go", "a fair amount of Go"},
				{`"just dirname for exact match"`, `"only the dirname for an exact match"`},
			},
			wording: []edit{
				{
					"I maintain a small dependency scanner called [deps](https://github.com/mad01/thismoon/tree/main/services/deps). It runs on my Mac and reads the packages my repos pin.",
					"[deps](https://github.com/mad01/thismoon/tree/main/services/deps) is a small dependency scanner that I maintain. On my Mac, it reads the packages my repos pin.",
				},
				{"So I had to ask whether my tool still earns its place.", "Does my tool still earn its place?"},
				{"The Go row is the big one.", "Look at the row for Go first."},
			},
			missing: []string{
				"number 6,900 2->1", // the frontmatter has it too
				"date 2026-11-09 1->0",
				"quote just dirname for exact match 1->0",
			},
			added: []string{
				"date 2026-11-19 0->1",
				"quote only the dirname for an exact match 0->1",
			},
		},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.path), func(t *testing.T) {
			before := readText(t, tt.path)
			after := applyEdits(t, before, append(slices.Clone(tt.facts), tt.wording...))
			checkDiff(t, Compare(before, after), tt.missing, tt.added)
		})
	}
}

// ripgrepRewrite says what the judge case human-ripgrep-why-not says, in
// another order and in other words.
const ripgrepRewrite = `### When is ripgrep the wrong tool?

PCRE2 support is opt-in and gives you look-around and backreferences. ripgrep
can also search for results that span multiple lines. It has most of what other
search tools offer by now, although adding every feature under the sun was not
the plan at first.

So these are probably the main reasons to pick something else:

- POSIX conformance, or a tool that is on every machine. ripgrep follows no
  standard and is not everywhere, even though Linux, macOS and Windows all run
  it. Good old grep is the best tool for that job.
- Another tool has a feature (or a bug) that you rely on and that ripgrep lacks.
  README files can't list them all, and this one doesn't.
- Another tool is faster in some edge case. (Please file a bug report!)
- You can't install ripgrep on your machine, or nobody has built it for your
  platform. (Please file a bug report!)
`

func TestCompareRewordedRealText(t *testing.T) {
	before := readText(t, filepath.Join(casesDir, "human-ripgrep-why-not.md"))
	_, before, _ = strings.Cut(before, "---\n###")
	diff := Compare("###"+before, ripgrepRewrite)
	checkDiff(t, diff, []string{}, []string{})
	if diff.Summary.FactsBefore == 0 {
		t.Error("found no facts before, so the test compares nothing")
	}
}

func TestCompareTextWithItself(t *testing.T) {
	for name, text := range realTexts(t) {
		t.Run(name, func(t *testing.T) {
			checkDiff(t, Compare(text, text), []string{}, []string{})
		})
	}
}

var (
	reSentenceGap = regexp.MustCompile(`([.!?])[ \n]+`)
	reLayoutLine  = regexp.MustCompile("(?m)^[ \t]*(?:[-*+#>|~`]|\\d+[.)])|^[a-z_]+: ")
)

// rotateSentences moves the first sentence of every paragraph to its end.
// Paragraphs with layout, code or a quote stay, since a sentence there can end
// inside one.
func rotateSentences(text string) (rotated string, moved int) {
	paragraphs := strings.Split(text, "\n\n")
	for i, p := range paragraphs {
		gap := reSentenceGap.FindStringSubmatchIndex(p)
		if gap == nil || reLayoutLine.MatchString(p) || strings.ContainsAny(p, "`\"“") {
			continue
		}
		paragraphs[i] = strings.TrimSpace(p[gap[1]:]) + " " + p[:gap[3]]
		moved++
	}
	return strings.Join(paragraphs, "\n\n"), moved
}

func TestCompareRotatedSentences(t *testing.T) {
	total := 0
	for name, text := range realTexts(t) {
		rotated, moved := rotateSentences(text)
		total += moved
		t.Run(name, func(t *testing.T) {
			checkDiff(t, Compare(text, rotated), []string{}, []string{})
		})
	}
	if total < 50 {
		t.Errorf("moved %d sentences, want at least 50 for a useful check", total)
	}
}
