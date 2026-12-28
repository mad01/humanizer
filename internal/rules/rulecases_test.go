package rules

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// valeTestReport is what `vale --output=JSON test --coverage` prints.
type valeTestReport struct {
	Results []struct {
		File   string `json:"file"`
		Name   string `json:"name"`
		Passed bool   `json:"passed"`
		Reason string `json:"reason"`
		// Got is the alerts of the case, one per line; Tags is how vale's
		// tagger read the input of a sequence rule, set when the case fails.
		Got  string `json:"got"`
		Tags string `json:"tags"`
	} `json:"results"`
	Uncovered []string `json:"uncovered"`
}

// TestRuleCases runs `vale test` on the rule files that carry a `tests` list.
// Each needs a case the rule fires on and a case it stays silent on: the first
// catches a dead pattern, the second one that is too wide.
func TestRuleCases(t *testing.T) {
	requireVale(t)
	help, err := exec.Command("vale", "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("vale --help: %v", err)
	}
	if !strings.Contains(string(help), "vale test") {
		t.Skip("this vale has no `vale test`; the rule cases need 3.24 or later")
	}
	files := rulesWithCases(t)
	args := append([]string{"--no-global", "--output=JSON", "test", "--coverage"}, files...)
	out, runErr := exec.Command("vale", args...).Output()
	var report valeTestReport
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("vale test: %v, output is not the JSON report: %v\n%s", runErr, err, out)
	}
	silent := map[string]bool{}
	for _, r := range report.Results {
		if !r.Passed {
			t.Errorf("%s, case %q: %s\ngot: %s\ntags: %s",
				filepath.Base(r.File), r.Name, r.Reason, r.Got, r.Tags)
		}
		if r.Got == "" {
			silent[filepath.Base(r.File)] = true
		}
	}
	for _, id := range report.Uncovered {
		t.Errorf("%s: no case makes the rule fire", id)
	}
	for _, f := range files {
		if !silent[filepath.Base(f)] {
			t.Errorf("%s: no case the rule stays silent on", filepath.Base(f))
		}
	}
}

// rulesWithCases returns the rule files of the pack that have a `tests` list.
func rulesWithCases(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, r := range All() {
		if r.File == "" {
			continue
		}
		data, err := os.ReadFile(r.File)
		if err != nil {
			t.Fatalf("read rule: %v", err)
		}
		if bytes.Contains(data, []byte(testCasesKey)) {
			files = append(files, r.File)
		}
	}
	if len(files) == 0 {
		t.Fatal("no rule file has test cases")
	}
	return files
}

// TestExtractedRulesHaveNoCases checks that a vale older than the `tests` key
// can load the extracted pack: no rule keeps its cases, and nothing but the
// cases is cut.
func TestExtractedRulesHaveNoCases(t *testing.T) {
	dest := t.TempDir()
	if err := EnsurePack(dest); err != nil {
		t.Fatalf("EnsurePack: %v", err)
	}
	topLevelKey := regexp.MustCompile(`(?m)^[a-z]+:`)
	err := fs.WalkDir(os.DirFS(dest), "styles", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		extracted, err := os.ReadFile(filepath.Join(dest, p))
		if err != nil {
			return err
		}
		source, err := os.ReadFile(filepath.Join(packRoot, p))
		if err != nil {
			return err
		}
		if bytes.Contains(extracted, []byte(testCasesKey)) {
			t.Errorf("%s: extracted with its test cases", p)
		}
		cut, ok := bytes.CutPrefix(source, extracted)
		if !ok {
			t.Errorf("%s: extracted text is not the start of the source", p)
		}
		if keys := topLevelKey.FindAll(cut, -1); len(cut) > 0 && len(keys) != 1 {
			t.Errorf("%s: extraction cut the keys %q; `tests` must be the last key", p, keys)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the extracted pack: %v", err)
	}
}
