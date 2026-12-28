package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// skippingVale stands in for a vale that skipped a rule and found nothing.
const skippingVale = `#!/bin/sh
echo 'W101 Skipped Humanizer.RuleOfThree on doc.md.' >&2
echo '{}'
`

// useSkippingVale puts skippingVale first on PATH.
func useSkippingVale(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "vale"), []byte(skippingVale), 0o755); err != nil {
		t.Fatalf("write vale: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestSkippedRuleReachesStderr runs every command that shells out to vale
// with a vale that skips a rule: the warning goes to stderr, a --json payload
// has it in notes, and a plain listing on stdout does not.
func TestSkippedRuleReachesStderr(t *testing.T) {
	useSkippingVale(t)
	tests := []struct {
		name     string
		args     []string
		wantJSON bool
	}{
		{name: "detect", args: []string{"detect", "--json", steCleanBrief}, wantJSON: true},
		{
			name:     "ste",
			args:     []string{"ste", "--profile", "procedure", "--json", steCleanBrief},
			wantJSON: true,
		},
		{name: "detect without JSON", args: []string{"detect", steCleanBrief}},
		{name: "ste without JSON", args: []string{"ste", "--profile", "procedure", steCleanBrief}},
		{name: "scan", args: []string{"scan", "--go", "--detect", writeFixture(t)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if _, err := execRootCmd(t, &stdout, &stderr, tt.args...); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !strings.Contains(stderr.String(), "vale: Skipped Humanizer.RuleOfThree") {
				t.Errorf("stderr = %q, want the skipped rule", stderr.String())
			}
			if !tt.wantJSON {
				if strings.Contains(stdout.String(), "RuleOfThree") {
					t.Errorf("stdout = %q, want no warning there", stdout.String())
				}
				return
			}
			var payload struct {
				Notes []string `json:"notes"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
				t.Fatalf("decode payload: %v\n%s", err, stdout.String())
			}
			want := []string{"vale: Skipped Humanizer.RuleOfThree on doc.md."}
			if !slices.Equal(payload.Notes, want) {
				t.Errorf("notes = %q, want %q", payload.Notes, want)
			}
		})
	}
}
