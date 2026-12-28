package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeTexts writes a before and an after file and returns their paths.
func writeTexts(t *testing.T, before, after string) (beforeFile, afterFile string) {
	t.Helper()
	dir := t.TempDir()
	beforeFile = filepath.Join(dir, "before.md")
	afterFile = filepath.Join(dir, "after.md")
	for path, text := range map[string]string{beforeFile: before, afterFile: after} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return beforeFile, afterFile
}

func TestFactsCmdExitCode(t *testing.T) {
	tests := []struct {
		name          string
		before, after string
		wantCode      int
		want          []string
	}{
		{
			name:   "nothing changed",
			before: "It takes 5 ms.",
			after:  "5 ms is what it takes.",
			want:   []string{"0 missing, 0 added (1 facts before, 1 after)"},
		},
		{
			name:     "a fact is missing",
			before:   "Intro.\n\nIt takes 5 ms.",
			after:    "It is fast.",
			wantCode: 1,
			want:     []string{"missing  number  line 3     1 -> 0  5 ms", "1 missing, 0 added"},
		},
		{
			name:   "an added fact does not fail",
			before: "It is fast.",
			after:  "It takes 5 ms.",
			want:   []string{"added    number", "0 -> 1  5 ms", "0 missing, 1 added"},
		},
		{
			name:     "a long fact is cut",
			before:   "```\n" + strings.Repeat("make test\n", 20) + "```\n",
			after:    "Run it.",
			wantCode: 1,
			want:     []string{"make test make test", "..."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before, after := writeTexts(t, tt.before, tt.after)
			out, code, err := runRootCmd(t, "facts", before, after)
			if err != nil {
				t.Fatalf("facts: %v", err)
			}
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d\n%s", code, tt.wantCode, out)
			}
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("output has no %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestFactsCmdErrors(t *testing.T) {
	before, after := writeTexts(t, "It takes 5 ms.", " \n")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "one file", args: []string{before}, want: "accepts 2 arg(s)"},
		{name: "no such file", args: []string{before, "no-such-file.md"}, want: "no-such-file.md"},
		{name: "stdin twice", args: []string{"-", "-"}, want: "only one of the two files"},
		{name: "empty before", args: []string{after, before}, want: "is empty"},
		{name: "unknown flag", args: []string{"--nope", before, after}, want: "unknown flag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, code, err := runRootCmd(t, append([]string{"facts"}, tt.args...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
			if code != factsExitError {
				t.Errorf("exit code = %d, want %d", code, factsExitError)
			}
		})
	}
}

// TestFactsMatchesMCP runs the check through both front ends and compares the
// JSON (docs/adr/0001). Empty lists must be lists on both sides.
func TestFactsMatchesMCP(t *testing.T) {
	session := connectMCP(t)
	tests := []struct {
		name          string
		before, after string
	}{
		{name: "changed", before: "Bo and Docker 5 ms, 2024.", after: "Bo and Docker 6 ms, 2024."},
		{name: "unchanged", before: "It takes 5 ms.", after: "It takes 5 ms."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before, after := writeTexts(t, tt.before, tt.after)
			fromCLI := cliPayload(t, "facts", "--json", before, after)
			fromMCP := mcpPayload(t, session, "humanizer_fact_diff",
				map[string]any{"before": tt.before, "after": tt.after})
			if !reflect.DeepEqual(fromCLI, fromMCP) {
				t.Errorf("CLI payload = %v\nMCP payload = %v", fromCLI, fromMCP)
			}
			for _, list := range []string{"missing", "added"} {
				if _, ok := fromCLI[list].([]any); !ok {
					t.Errorf("%s = %v, want a list", list, fromCLI[list])
				}
			}
		})
	}
}

// TestRewriteCmdReportsFacts checks that a rewrite by a model backend names
// the fact it lost, in the plain report and in the JSON one.
func TestRewriteCmdReportsFacts(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"message":{"content":"It is fast."}}`))
	}))
	defer model.Close()
	file, _ := writeTexts(t, "It takes 5 ms.", "")
	args := []string{"rewrite", "--backend", "ollama", "--model", "m", "--base-url", model.URL, file}
	for flag, want := range map[string]string{
		"":             "missing  number  line 1     1 -> 0  5 ms",
		"--json-stats": `"value": "5 ms"`,
	} {
		run := args
		if flag != "" {
			run = append([]string{"rewrite", flag}, args[1:]...)
		}
		out, code, err := runRootCmd(t, run...)
		if err != nil || code != 0 {
			t.Fatalf("rewrite %s: code %d, %v", flag, code, err)
		}
		if !strings.Contains(out, want) {
			t.Errorf("rewrite %s: output has no %q:\n%s", flag, want, out)
		}
	}
}
