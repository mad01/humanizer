package rules

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseValeJSONMapShape(t *testing.T) {
	payload := []byte(
		`{"stdin.md":[{"Check":"Humanizer.AIVocabulary","Line":3,"Match":"delve","Message":"AI vocab","Severity":"warning","Span":[12,17]}]}`,
	)
	findings, err := parseValeJSON(payload)
	if err != nil {
		t.Fatalf("parseValeJSON: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(findings))
	}
	f := findings[0]
	if f.RuleID != "Humanizer.AIVocabulary" {
		t.Errorf("rule id: got %q", f.RuleID)
	}
	if f.Line != 3 || f.Column != 12 {
		t.Errorf("position: got line=%d col=%d", f.Line, f.Column)
	}
	if f.Severity != "warning" {
		t.Errorf("severity: got %q", f.Severity)
	}
}

func TestParseValeJSONEmpty(t *testing.T) {
	cases := [][]byte{[]byte(``), []byte(`{}`), []byte(`[]`), []byte(`{"stdin.md":[]}`)}
	for _, c := range cases {
		findings, err := parseValeJSON(c)
		if err != nil {
			t.Fatalf("parseValeJSON(%q): %v", string(c), err)
		}
		if len(findings) != 0 {
			t.Errorf("parseValeJSON(%q): expected 0 findings, got %d", string(c), len(findings))
		}
	}
}

func TestSeverityRank(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 1}, {"suggestion", 1}, {"warning", 2}, {"error", 3}, {"bogus", 0},
	}
	for _, c := range cases {
		if got := severityRank(c.in); got != c.want {
			t.Errorf("severityRank(%q)=%d, want %d", c.in, got, c.want)
		}
	}
}

// writeFile writes content to path, creating the folders above it.
func writeFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// fakeVale writes a shell script that stands in for vale and returns its path.
func fakeVale(t *testing.T, script string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "vale")
	writeFile(t, bin, "#!/bin/sh\nfor file; do :; done\n"+script+"\n", 0o755)
	return bin
}

// TestDetectReportsSkippedRules covers the warning vale 3.33 prints when it
// skips a rule and still exits 0 or 1: it comes back as a note, and the temp
// file's path stays out of it.
func TestDetectReportsSkippedRules(t *testing.T) {
	const warning = `echo "W101 Skipped Humanizer.RuleOfThree on $file, ` +
		`where one of its patterns did not finish within 2s." >&2`
	const alert = `echo '{"a.md":[{"Check":"Humanizer.EmDashOveruse","Severity":"error","Line":1}]}'`
	note := "vale: Skipped Humanizer.RuleOfThree on the text, " +
		"where one of its patterns did not finish within 2s."
	tests := []struct {
		name         string
		script       string
		wantFindings int
		wantNotes    []string
	}{
		{name: "clean run", script: "echo '{}'"},
		{name: "skipped rule", script: warning + "\necho '{}'", wantNotes: []string{note}},
		{
			name:         "skipped rule beside an alert",
			script:       warning + "\n" + alert + "\nexit 1",
			wantFindings: 1,
			wantNotes:    []string{note},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings, notes, err := Detect(context.Background(), "Some text.\n", DetectOptions{
				CacheDir:   t.TempDir(),
				ValeBinary: fakeVale(t, tt.script),
			})
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if len(findings) != tt.wantFindings {
				t.Errorf("findings = %+v, want %d", findings, tt.wantFindings)
			}
			if !slices.Equal(notes, tt.wantNotes) {
				t.Errorf("notes = %q, want %q", notes, tt.wantNotes)
			}
		})
	}
}

// TestDetectFailsWhenValeCannotLint covers exit code 2: vale 3.33 prints an
// empty result on stdout there too, which must not read as clean text.
func TestDetectFailsWhenValeCannotLint(t *testing.T) {
	_, _, err := Detect(context.Background(), "Some text.\n", DetectOptions{
		CacheDir:   t.TempDir(),
		ValeBinary: fakeVale(t, "echo '{}'\necho 'match timed out' >&2\nexit 2"),
	})
	if err == nil || !strings.Contains(err.Error(), "match timed out") {
		t.Fatalf("Detect error = %v, want vale's own message", err)
	}
}

// TestExecValeSkippedRule makes the real vale run out of time on a pattern
// that backtracks without end, so the warning TestDetectReportsSkippedRules
// imitates is known to exist.
func TestExecValeSkippedRule(t *testing.T) {
	requireVale(t)
	help, err := exec.Command("vale", "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("vale --help: %v", err)
	}
	if !strings.Contains(string(help), "--no-skip") {
		t.Skip("this vale predates 3.33.1, which skips a rule that runs out of time")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".vale.ini")
	writeFile(t, cfg, "StylesPath = styles\n[*.md]\nBasedOnStyles = Slow\n", 0o600)
	writeFile(t, filepath.Join(dir, "styles", "Slow", "Backtrack.yml"), `extends: existence
message: "slow %s"
nonword: true
tokens:
  - (x)?(?:(?:a|aa)+)+\1b
`, 0o600)
	doc := filepath.Join(dir, "doc.md")
	writeFile(t, doc, "x"+strings.Repeat("a", 60)+" b\n", 0o600)

	_, notes, err := execVale(context.Background(), "vale", cfg, doc, 0)
	if err != nil {
		t.Fatalf("execVale: %v", err)
	}
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "vale: Skipped Slow.Backtrack on ") {
		t.Errorf("notes = %q, want one note that names the skipped rule", notes)
	}
}

// TestDetectIgnoresUserConfig runs with a user-level vale config that switches
// a rule off and adds the Vale style: neither may change the findings.
func TestDetectIgnoresUserConfig(t *testing.T) {
	requireVale(t)
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	writeFile(t, filepath.Join(config, "vale", ".vale.ini"),
		"[*.md]\nBasedOnStyles = Vale\nHumanizer.EmDashOveruse = NO\n", 0o600)

	findings := detectText(t, "The buildd is fast — most runs finish.\n", DetectOptions{})
	if len(findings) != 1 || findings[0].RuleID != "Humanizer.EmDashOveruse" {
		t.Errorf("findings = %+v, want one Humanizer.EmDashOveruse", findings)
	}
}

// TestDetectFileExtensions checks which files each vale config covers: the
// same sentence has the same findings under every prose extension, and a file
// of another type gets a note, since vale says nothing about it.
func TestDetectFileExtensions(t *testing.T) {
	requireVale(t)
	const text = "When the robust testament finishes and the service has restarted, open the " +
		"settings page, choose the account you want to connect and paste the token it issued.\n"
	cache, dir := t.TempDir(), t.TempDir()
	for _, tt := range []struct {
		profile Profile
		want    []string
	}{
		{"", []string{"Humanizer.AIVocabulary", "Humanizer.AIVocabulary"}},
		{ProfileMessage, []string{
			"Humanizer.AIVocabulary", "Humanizer.AIVocabulary", "Humanizer.SentenceLength",
		}},
		{ProfileDescription, []string{"STE.DescriptionSentenceLength"}},
	} {
		for _, name := range []string{"f.md", "f.markdown", "f.txt", "f.go", "f.TXT"} {
			t.Run(string(tt.profile)+" "+name, func(t *testing.T) {
				file := filepath.Join(dir, name)
				writeFile(t, file, text, 0o600)
				findings, notes, err := DetectFile(context.Background(), file,
					DetectOptions{CacheDir: cache, Profile: tt.profile})
				if err != nil {
					t.Fatalf("DetectFile: %v", err)
				}
				var got []string
				for _, f := range findings {
					got = append(got, f.RuleID)
				}
				slices.Sort(got)
				if slices.Contains(proseExtensions, filepath.Ext(name)) {
					if !slices.Equal(got, tt.want) || len(notes) != 0 {
						t.Errorf("rules = %q, notes = %q; want %q and no note", got, notes, tt.want)
					}
					return
				}
				if len(got) != 0 || len(notes) != 1 ||
					!strings.Contains(notes[0], "did not run on "+name) ||
					!strings.Contains(notes[0], "humanizer_scan_go") {
					t.Errorf("rules = %q, notes = %q; want one note that names the file "+
						"and the tool for Go", got, notes)
				}
			})
		}
	}
}

// TestValeVersionPins holds every file that names the vale version to
// ValeVersion, so a bump cannot leave one behind.
func TestValeVersionPins(t *testing.T) {
	root := filepath.Join("..", "..")
	tests := []struct{ file, want string }{
		{filepath.Join(".github", "workflows", "ci.yml"), `VALE_VERSION: "` + ValeVersion + `"`},
		{"CLAUDE.md", "validated against vale " + ValeVersion},
		{"README.md", valeMiseInstall},
		{"README.md", valeGoInstall},
		{"operating.md", valeMiseInstall},
		{"operating.md", valeGoInstall},
	}
	for _, tt := range tests {
		data, err := os.ReadFile(filepath.Join(root, tt.file))
		if err != nil {
			t.Fatalf("read %s: %v", tt.file, err)
		}
		if !strings.Contains(string(data), tt.want) {
			t.Errorf("%s does not name %q", tt.file, tt.want)
		}
	}
}
