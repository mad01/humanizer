package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/rules"
)

func TestLoadCorpus(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"human-old.md":       "---\ndate: 2015-03-04\n---\n# Title\n\nFour words of prose.\n",
		"human-new.md":       "---\ndate: \"2026-02-13T10:00:00Z\"\n---\nNew prose.\n",
		"ai-old.md":          "---\ndate: 2015-03-04\n---\nOther prose.\n",
		"sub/human-deep.md":  "---\ndate: 2021-12-31\n---\nDeep prose.\n",
		"human-not-prose.go": "package x\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name, files, before string
		want                []string
	}{
		{"no filter", "", "", []string{"ai-old.md", "human-new.md", "human-old.md", "human-deep.md"}},
		{"by name", "^human-", "", []string{"human-new.md", "human-old.md", "human-deep.md"}},
		{"by name and date", "^human-", "2022-01-01", []string{"human-old.md", "human-deep.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := parseFilter(tt.files, tt.before)
			if err != nil {
				t.Fatalf("parseFilter: %v", err)
			}
			docs, err := loadCorpus([]string{dir}, f)
			if err != nil {
				t.Fatalf("loadCorpus: %v", err)
			}
			var got []string
			for _, d := range docs {
				got = append(got, d.name)
				if strings.Contains(d.text, "date:") {
					t.Errorf("%s: the text still has its frontmatter", d.name)
				}
				if d.name == "human-old.md" && d.words != 5 {
					t.Errorf("%s: %d words, want 5 with the heading", d.name, d.words)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("files = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestLoadCorpusNeedsDate checks that a file with no date fails a dated run:
// left out without a word, it would shrink the corpus unseen.
func TestLoadCorpusNeedsDate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("Prose.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := parseFilter("", "2022-01-01")
	if err != nil {
		t.Fatalf("parseFilter: %v", err)
	}
	if _, err := loadCorpus([]string{dir}, f); err == nil || !strings.Contains(err.Error(), "date") {
		t.Errorf("loadCorpus error = %v, want one about the missing date", err)
	}
}

func TestWriteReport(t *testing.T) {
	pack := []rules.Rule{
		{ID: "Humanizer.Quiet", DefaultSeverity: "error"},
		{ID: "Humanizer.Rare", DefaultSeverity: "suggestion"},
		{ID: "Humanizer.Wide", DefaultSeverity: "warning"},
	}
	rare, wide := rules.Finding{RuleID: "Humanizer.Rare"}, rules.Finding{RuleID: "Humanizer.Wide"}
	docs := []document{
		{name: "a.md", words: 300, findings: []rules.Finding{rare, rare, rare, wide}},
		{name: "b.md", words: 200, findings: []rules.Finding{wide}},
	}
	want := `## test texts

2 files, 500 words, 3 rules.

| rule | level | files hit | share of files | findings | per 1000 words |
|---|---|---|---|---|---|
| Wide | warning | 2 | 100% | 2 | 4.00 |
| Rare | suggestion | 1 | 50% | 3 | 6.00 |

No finding (1 rules): Quiet.
`
	var got strings.Builder
	writeReport(&got, "test texts", docs, pack)
	if got.String() != want {
		t.Errorf("report:\n%s\nwant:\n%s", got.String(), want)
	}
}
