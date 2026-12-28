package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mad01/humanizer/internal/mcpserver"
	"github.com/mad01/humanizer/internal/rules"
)

// longForMessage is one sentence of 27 words: over the message cap and under
// the pack's own.
const longForMessage = "When the build finishes and the service has restarted, open the settings " +
	"page, choose the account you want to connect and paste the token the provider issued.\n"

// TestDetectCmdProfile checks the --json payload with and without a text
// type: the cap that applies, and the profile field that is there only when a
// profile ran (docs/adr/0001).
func TestDetectCmdProfile(t *testing.T) {
	requireVale(t)
	file := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(file, []byte(longForMessage), 0o600); err != nil {
		t.Fatalf("write draft: %v", err)
	}
	tests := []struct {
		name        string
		args        []string
		wantProfile string
		wantTotal   int
	}{
		{
			name:        "message",
			args:        []string{"--profile", "message"},
			wantProfile: "message",
			wantTotal:   1,
		},
		{name: "doc", args: []string{"--profile", "doc"}, wantProfile: "doc"},
		{name: "no profile"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append(
				[]string{"detect", "--json", "--rule", "Humanizer.SentenceLength"},
				tt.args...)
			out, _, err := runRootCmd(t, append(args, file)...)
			if err != nil {
				t.Fatalf("detect: %v\n%s", err, out)
			}
			var payload struct {
				Summary rules.Summary `json:"summary"`
				Profile *string       `json:"profile"`
			}
			if err := json.Unmarshal([]byte(out), &payload); err != nil {
				t.Fatalf("decode payload: %v\n%s", err, out)
			}
			if payload.Summary.Total != tt.wantTotal {
				t.Errorf("total = %d, want %d\n%s", payload.Summary.Total, tt.wantTotal, out)
			}
			if tt.wantProfile == "" {
				if payload.Profile != nil {
					t.Errorf("profile = %q, want no such field", *payload.Profile)
				}
				return
			}
			if payload.Profile == nil || *payload.Profile != tt.wantProfile {
				t.Errorf("payload has no profile %q:\n%s", tt.wantProfile, out)
			}
		})
	}
}

func TestDetectCmdProfileErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "STE profile points at the ste command",
			args: []string{"--profile", "procedure"},
			want: "humanizer ste --profile procedure",
		},
		{name: "unknown profile", args: []string{"--profile", "email"}, want: "unknown profile"},
		{
			name: "STE profile on the statistical path",
			args: []string{"--statistical", "--profile", "description"},
			want: "humanizer ste --profile description",
		},
		{
			name: "unknown profile on the statistical path",
			args: []string{"--statistical", "--profile", "email"},
			want: "unknown profile",
		},
		{
			name: "word budget for the vale rules",
			args: []string{"--profile", "message", "--max-words", "60"},
			want: "add --statistical",
		},
		{
			name: "word budget with a profile that has none",
			args: []string{"--statistical", "--profile", "blog", "--max-words", "60"},
			want: "needs profile message, not blog",
		},
		{
			name: "word budget without a profile",
			args: []string{"--statistical", "--max-words", "60"},
			want: "needs profile message",
		},
		{
			name: "word budget of zero",
			args: []string{"--statistical", "--profile", "message", "--max-words", "0"},
			want: "at least 1, got 0",
		},
		{
			name: "unknown rule",
			args: []string{"--rule", "Humanizer.AIVocabulary", "--rule", "Humanizer.Nope"},
			want: `unknown rule "Humanizer.Nope"`,
		},
		{
			name: "unknown rule on the statistical path",
			args: []string{"--statistical", "--rule", "Humanizer.Nope"},
			want: `unknown statistical rule "Humanizer.Nope"`,
		},
		{
			name: "vale rule on the statistical path",
			args: []string{"--statistical", "--rule", "Humanizer.AIVocabulary"},
			want: `unknown statistical rule "Humanizer.AIVocabulary"`,
		},
		{
			name: "whole-text rule without its profile",
			args: []string{"--statistical", "--profile", "blog", "--rule", "Humanizer.WordBudget"},
			want: "Humanizer.WordBudget runs only with profile message",
		},
		{
			name: "STE rule with a text type",
			args: []string{"--profile", "message", "--rule", "STE.IngForm"},
			want: "STE.IngForm runs only with a profile of the STE style",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := runRootCmd(
				t,
				append(append([]string{"detect"}, tt.args...), steCleanBrief)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

// TestDetectUnknownRuleMatchesMCP checks that both front ends reject an unknown
// rule ID with the same error, and that the CLI exits with its error code. The
// text is blank, which a run without the check would call clean.
func TestDetectUnknownRuleMatchesMCP(t *testing.T) {
	const id = "Humanizer.Nope"
	file := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatalf("write draft: %v", err)
	}
	out, code, err := runRootCmd(t, "detect", "--rule", id, file)
	if err == nil || code != 1 {
		t.Fatalf("exit = %d, err = %v; want 1 and an error\n%s", code, err, out)
	}
	session := connectMCP(t)
	for tool, args := range map[string]map[string]any{
		"humanizer_detect":      {"text": "Some text.", "rules": []string{id}},
		"humanizer_detect_file": {"path": file, "rules": []string{id}},
	} {
		res, callErr := session.CallTool(
			context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if callErr != nil || !res.IsError {
			t.Fatalf("call %s: %v, %+v; want a tool error", tool, callErr, res)
		}
		got := res.Content[0].(*mcp.TextContent).Text
		if want := tool + ": " + err.Error(); got != want {
			t.Errorf("%s error = %q, want %q", tool, got, want)
		}
	}
}

// TestDetectStatisticalMatchesMCP runs the statistical checks through both
// front ends and compares the JSON: same fields, same values, and a
// text_profile only when a profile ran (docs/adr/0001).
func TestDetectStatisticalMatchesMCP(t *testing.T) {
	const post = "../../testdata/layout/osv-scanner-vs-deps.md"
	text, err := os.ReadFile(post)
	if err != nil {
		t.Fatalf("read post: %v", err)
	}
	session := connectMCP(t)
	tests := []struct {
		name            string
		args            []string
		mcpArgs         map[string]any
		wantTextProfile any
		wantRule        string
	}{
		{name: "no profile", mcpArgs: map[string]any{}},
		{
			name:            "blog",
			args:            []string{"--profile", "blog"},
			mcpArgs:         map[string]any{"profile": "blog"},
			wantTextProfile: "blog",
			wantRule:        "Humanizer.HeadingRate",
		},
		{
			name:            "message with a budget",
			args:            []string{"--profile", "message", "--max-words", "500"},
			mcpArgs:         map[string]any{"profile": "message", "max_words": 500},
			wantTextProfile: "message",
			wantRule:        "Humanizer.WordBudget",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fromCLI := cliPayload(t,
				append(append([]string{"detect", "--statistical", "--json"}, tt.args...), post)...)
			tt.mcpArgs["text"] = string(text)
			fromMCP := mcpPayload(t, session, "humanizer_detect_statistical", tt.mcpArgs)
			if !reflect.DeepEqual(fromCLI, fromMCP) {
				t.Errorf("CLI payload = %v\nMCP payload = %v", fromCLI, fromMCP)
			}
			if got := fromCLI["text_profile"]; got != tt.wantTextProfile {
				t.Errorf("text_profile = %v, want %v", got, tt.wantTextProfile)
			}
			if tt.wantRule != "" &&
				!strings.Contains(fmt.Sprint(fromCLI["findings"]), tt.wantRule) {
				t.Errorf("payload has no %s: %v", tt.wantRule, fromCLI)
			}
		})
	}
}

// TestDetectMatchesMCP runs the vale rules through both front ends and
// compares the JSON, notes included: those of the glossary and those of vale
// (docs/adr/0001).
func TestDetectMatchesMCP(t *testing.T) {
	requireVale(t)
	text, err := os.ReadFile(steSloppyBrief)
	if err != nil {
		t.Fatalf("read brief: %v", err)
	}
	repo := t.TempDir()
	glossary := "**Tool**:\nA CLI.\n_Avoid_: binary, --bin\n"
	if err := os.WriteFile(filepath.Join(repo, "CONTEXT.md"), []byte(glossary), 0o600); err != nil {
		t.Fatalf("write CONTEXT.md: %v", err)
	}
	const (
		skippedTerm = `CONTEXT.md:3: skipped "--bin"`
		skippedRule = "vale: Skipped Humanizer.RuleOfThree"
	)
	tests := []struct {
		name         string
		args         []string
		mcpArgs      map[string]any
		skipRule     bool
		wantFindings bool
		wantNotes    []string // a part of each note, in order
	}{
		{name: "detect", args: []string{"detect"}, mcpArgs: map[string]any{}, wantFindings: true},
		{
			name:         "detect with a profile",
			args:         []string{"detect", "--profile", "message"},
			mcpArgs:      map[string]any{"profile": "message"},
			wantFindings: true,
		},
		{
			name:      "detect with a skipped rule",
			args:      []string{"detect"},
			mcpArgs:   map[string]any{},
			skipRule:  true,
			wantNotes: []string{skippedRule},
		},
		{
			name:         "ste with a glossary",
			args:         []string{"ste", "--profile", "procedure", "--repo", repo},
			mcpArgs:      map[string]any{"profile": "procedure", "repo": repo},
			wantFindings: true,
			wantNotes:    []string{skippedTerm},
		},
		{
			name:      "ste with a glossary and a skipped rule",
			args:      []string{"ste", "--profile", "procedure", "--repo", repo},
			mcpArgs:   map[string]any{"profile": "procedure", "repo": repo},
			skipRule:  true,
			wantNotes: []string{skippedTerm, skippedRule},
		},
	}
	session := connectMCP(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipRule {
				useSkippingVale(t)
			}
			fromCLI := cliPayload(t, append(tt.args, "--json", steSloppyBrief)...)
			tt.mcpArgs["text"] = string(text)
			fromMCP := mcpPayload(t, session, "humanizer_detect", tt.mcpArgs)
			if !reflect.DeepEqual(fromCLI, fromMCP) {
				t.Errorf("CLI payload = %v\nMCP payload = %v", fromCLI, fromMCP)
			}
			if findings := fromCLI["findings"].([]any); (len(findings) > 0) != tt.wantFindings {
				t.Errorf("findings = %v, want some: %v", findings, tt.wantFindings)
			}
			notes, ok := fromCLI["notes"].([]any)
			if ok != (len(tt.wantNotes) > 0) || len(notes) != len(tt.wantNotes) {
				t.Fatalf("notes = %q, want %q", notes, tt.wantNotes)
			}
			for i, want := range tt.wantNotes {
				if !strings.Contains(notes[i].(string), want) {
					t.Errorf("note %q lacks %q", notes[i], want)
				}
			}
		})
	}
}

// cliPayload runs humanizer with args and decodes the JSON on stdout.
func cliPayload(t *testing.T, args ...string) map[string]any {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if _, err := execRootCmd(t, &stdout, &stderr, args...); err != nil {
		t.Fatalf("humanizer %v: %v\n%s", args, err, stderr.String())
	}
	var payload map[string]any
	dec := json.NewDecoder(&stdout)
	dec.UseNumber() // as the MCP client decodes structured content
	if err := dec.Decode(&payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	return payload
}

// mcpPayload calls an MCP tool and returns its structured result.
func mcpPayload(t *testing.T, s *mcp.ClientSession, tool string, args map[string]any) any {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("call %s: %v, %+v", tool, err, res)
	}
	return res.StructuredContent
}

// connectMCP returns a client session with an in-process humanizer MCP server.
func connectMCP(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	server, err := mcpserver.New("test").Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestDetectStatisticalOutput checks the plain listing of a profile run.
func TestDetectStatisticalOutput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "reply.md")
	if err := os.WriteFile(file, []byte("It is **done** now.\n"), 0o600); err != nil {
		t.Fatalf("write reply: %v", err)
	}
	out, _, err := runRootCmd(t, "detect", "--statistical", "--profile", "message",
		"--max-words", "3", file)
	if err != nil {
		t.Fatalf("detect: %v\n%s", err, out)
	}
	for _, want := range []string{
		"WARN  [Humanizer.WordBudget]  The text has 4 words, lists and headings included; the budget is 3.",
		"INFO  [Humanizer.MarkupInMessage]  Headings: 0, bold spans: 1;",
		"2 findings (error=0 warning=1 suggestion=1)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("listing has no %q:\n%s", want, out)
		}
	}
}

// TestDetectStatisticalFilters checks --rule and --min-severity on the
// statistical path, with a text that has an error, a warning and a suggestion.
func TestDetectStatisticalFilters(t *testing.T) {
	file := filepath.Join(t.TempDir(), "reply.md")
	text := "It is **done** now — " + strings.Repeat("and more of it ", 40) + "\n"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatalf("write reply: %v", err)
	}
	const (
		dash   = "Humanizer.EmDashDensity"
		budget = "Humanizer.WordBudget"
		markup = "Humanizer.MarkupInMessage"
	)
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "one rule", args: []string{"--rule", budget}, want: []string{budget}},
		{
			name: "two rules",
			args: []string{"--rule", markup, "--rule", budget},
			want: []string{budget, markup},
		},
		{
			name: "warnings and up",
			args: []string{"--min-severity", "warning"},
			want: []string{budget},
		},
		{name: "errors only", args: []string{"--min-severity", "error"}},
		{
			name: "a rule below the severity",
			args: []string{"--min-severity", "error", "--rule", budget},
		},
		{name: "a rule that is quiet", args: []string{"--rule", dash}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"detect", "--statistical", "--profile", "message"}, tt.args...)
			payload := cliPayload(t, append(args, "--json", file)...)
			got := []string{}
			for _, f := range payload["findings"].([]any) {
				got = append(got, f.(map[string]any)["rule_id"].(string))
			}
			if !slices.Equal(got, append([]string{}, tt.want...)) {
				t.Errorf("rules = %q, want %q", got, tt.want)
			}
			summary := payload["summary"].(map[string]any)
			if want := json.Number(strconv.Itoa(len(tt.want))); summary["total"] != want {
				t.Errorf("summary total = %v, want %v", summary["total"], want)
			}
			out, _, err := runRootCmd(t, append(args, file)...)
			if err != nil {
				t.Fatalf("detect: %v\n%s", err, out)
			}
			for _, id := range []string{dash, budget, markup} {
				if strings.Contains(out, id) != slices.Contains(tt.want, id) {
					t.Errorf("listing = %s\nwant only %q", out, tt.want)
				}
			}
		})
	}
}

// TestRulesProfilesCmd checks that the listing holds every profile and its
// limits.
func TestRulesProfilesCmd(t *testing.T) {
	out, _, err := runRootCmd(t, "rules", "profiles")
	if err != nil {
		t.Fatalf("rules profiles: %v", err)
	}
	for _, want := range []string{
		"procedure", "description", "message", "blog", "doc", "pr",
		"at most 25 words in a sentence and 70 in a paragraph",
		"whole text, with detect --statistical: at most 120 words",
		"whole text, with detect --statistical: none",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("listing has no %q:\n%s", want, out)
		}
	}
}
