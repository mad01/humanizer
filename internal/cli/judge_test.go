package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/judge"
)

const (
	unclearText = "The importer puts each row in the buffer.\n\n" +
		"The basin holds 500 rows. The pool size is a dial\nworth turning.\n"

	fakeVerdictReply = `{"verdict":"likely_human","confidence":60,"signals":[` +
		`{"pattern":"tidy arc","severity":"suggestion","excerpt":"The importer"}],"summary":"plain"}`
	fakeClarityReply = `{"findings":[` +
		`{"kind":"figure_of_speech","quote":"a dial worth turning","problem":"It is a setting.",` +
		`"plainer":"a setting worth changing"},` +
		`{"kind":"name_change","quote":"The basin","problem":"This is the buffer.",` +
		`"plainer":"The buffer"},` +
		`{"kind":"figure_of_speech","quote":"a lever to pull","problem":"Not in the text.",` +
		`"plainer":"an option"}],"summary":"Two unclear spots."}`
	fakeClearReply = `{"findings":[],"summary":"The passage is clear."}`
)

// useFakeProvider points the judge at a LiteLLM stand-in on this machine
// and clears every other provider variable, so no test can reach a model.
// The stand-in answers the clarity prompt with clarityReply and the verdict
// prompt with fakeVerdictReply; any other prompt is an error.
func useFakeProvider(t *testing.T, clarityReply string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		reply := ""
		switch req.Messages[0].Content {
		case judge.ClarityPrompt:
			reply = clarityReply
		case judge.SystemPrompt:
			reply = fakeVerdictReply
		default:
			http.Error(w, "unknown prompt", http.StatusBadRequest)
			return
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"model": req.Model,
			"choices": []any{
				map[string]any{"message": map[string]any{"role": "assistant", "content": reply}},
			},
		}); err != nil {
			t.Errorf("fake provider: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	for _, name := range []string{
		"HUMANIZER_BACKEND", "HUMANIZER_MODEL", "OPENROUTER_API_KEY", "LITELLM_API_KEY",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("LITELLM_BASE_URL", srv.URL)
}

func writeUnclearText(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(path, []byte(unclearText), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestJudgeJSONMatchesMCP holds both modes to docs/adr/0001: the --json
// output of the command is the object the MCP tool returns.
func TestJudgeJSONMatchesMCP(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		tool         string
		clarityReply string
		want         string
	}{
		{
			name: "verdict",
			tool: "humanizer_judge",
			want: `{"verdict":"likely_human","confidence":0.6,"signals":[
				{"pattern":"tidy arc","severity":"suggestion","excerpt":"The importer"}],
				"summary":"plain","backend":"litellm","model":"claude-haiku-5-5"}`,
		},
		{
			name:         "clarity",
			args:         []string{"--clarity"},
			tool:         "humanizer_clarity",
			clarityReply: fakeClarityReply,
			want: `{"findings":[
				{"line":3,"kind":"name_change","quote":"The basin","problem":"This is the buffer.",
				"plainer":"The buffer"},
				{"line":3,"kind":"figure_of_speech","quote":"a dial worth turning",
				"problem":"It is a setting.","plainer":"a setting worth changing"}],
				"summary":"Two unclear spots.",
				"notes":["1 finding dropped: its quote is not in the text"],
				"backend":"litellm","model":"claude-haiku-5-5"}`,
		},
		{
			name:         "clarity of a clear text",
			args:         []string{"--clarity"},
			tool:         "humanizer_clarity",
			clarityReply: fakeClearReply,
			want: `{"findings":[],"summary":"The passage is clear.",
				"backend":"litellm","model":"claude-haiku-5-5"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useFakeProvider(t, tt.clarityReply)
			var stdout, stderr bytes.Buffer
			args := append([]string{"judge", "--json"}, tt.args...)
			code, err := execRootCmd(t, &stdout, &stderr, append(args, writeUnclearText(t))...)
			if err != nil || code != 0 {
				t.Fatalf("judge: code %d, err %v", code, err)
			}
			var want, cli any
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(stdout.Bytes(), &cli); err != nil {
				t.Fatalf("decode CLI JSON: %v\n%s", err, stdout.String())
			}
			if !reflect.DeepEqual(cli, want) {
				t.Errorf("CLI JSON:\n got %v\nwant %v", cli, want)
			}
			viaMCP := callTool(t, tt.tool, map[string]any{"text": unclearText})
			if !reflect.DeepEqual(cli, viaMCP) {
				t.Errorf("CLI JSON and MCP result differ:\ncli: %v\nmcp: %v", cli, viaMCP)
			}
		})
	}
}

// TestJudgeClarityOutput checks the plain listing: one block per finding on
// stdout, the dropped finding on stderr, and exit code 0 with findings.
func TestJudgeClarityOutput(t *testing.T) {
	useFakeProvider(t, fakeClarityReply)
	var stdout, stderr bytes.Buffer
	code, err := execRootCmd(t, &stdout, &stderr, "judge", "--clarity", writeUnclearText(t))
	if err != nil || code != 0 {
		t.Errorf("code %d, err %v; want exit 0 with findings present", code, err)
	}
	const want = `clarity findings: 2 (litellm claude-haiku-5-5)
summary: Two unclear spots.

line 3  name_change
  quote:   "The basin"
  problem: This is the buffer.
  plainer: "The buffer"

line 3  figure_of_speech
  quote:   "a dial worth turning"
  problem: It is a setting.
  plainer: "a setting worth changing"
`
	if stdout.String() != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout.String(), want)
	}
	if !strings.Contains(stderr.String(), "1 finding dropped") {
		t.Errorf("stderr = %q, want the dropped finding", stderr.String())
	}
}

// TestJudgeClarityFailureExitsNonZero: a reply that breaks the contract
// twice is a failed run, not a text without findings.
func TestJudgeClarityFailureExitsNonZero(t *testing.T) {
	useFakeProvider(t, `{"summary":"fine"}`)
	var stdout, stderr bytes.Buffer
	code, err := execRootCmd(t, &stdout, &stderr, "judge", "--clarity", writeUnclearText(t))
	if err == nil || code == 0 {
		t.Errorf("code %d, err %v; want a failure", code, err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", stdout.String())
	}
}
