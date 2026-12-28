package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mad01/humanizer/internal/judge"
	"github.com/mad01/thismoon/kit/evalbatch"
	"github.com/mad01/thismoon/kit/llm"
	"github.com/mad01/thismoon/kit/progstatus"
)

// clarityFake answers a passage with the reply whose key it holds, or with
// no findings. It refuses any system prompt but the clarity one.
type clarityFake struct {
	replies map[string]string

	mu    sync.Mutex
	calls int
}

func (f *clarityFake) selectBackend(opts llm.Options) (llm.Backend, error) {
	return clarityFakeBackend{f: f, opts: opts}, nil
}

type clarityFakeBackend struct {
	f    *clarityFake
	opts llm.Options
}

func (b clarityFakeBackend) Name() string  { return "fake" }
func (b clarityFakeBackend) Model() string { return b.opts.Model }

func (b clarityFakeBackend) Complete(_ context.Context, system, user string) (string, error) {
	b.f.mu.Lock()
	b.f.calls++
	b.f.mu.Unlock()
	if system != judge.ClarityPrompt {
		return "", errors.New("fake: not the clarity prompt")
	}
	if b.opts.Observe != nil {
		b.opts.Observe(llm.CallInfo{
			Model: b.opts.Model, PromptTokens: fakePromptTokens,
			CompletionTokens: fakeCompletionTokens, Status: http.StatusOK, Latency: fakeLatency,
		})
	}
	for key, reply := range b.f.replies {
		if strings.Contains(user, key) {
			return reply, nil
		}
	}
	return `{"findings":[],"summary":"clear"}`, nil
}

func finding(quote string) judge.ClarityFinding {
	return judge.ClarityFinding{Kind: judge.KindFigureOfSpeech, Quote: quote}
}

// TestShippedLabels loads the label file with the shipped cases, which
// checks every quote, and runs the oracle over them.
func TestShippedLabels(t *testing.T) {
	cases, err := loadCases("cases")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := loadLabels("clarity/labels.json", cases)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := printClarityOracle(&out, clarityCases(cases, labels), labels, 1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "| 100% | 0.0 | 0% |") {
		t.Errorf("the oracle does not score 100%% recall and no false alarm:\n%s", out.String())
	}
}

// TestClarityPromptSharesNoEvalText keeps the eval honest: a prompt that
// quotes a case would be tested on what it was told.
func TestClarityPromptSharesNoEvalText(t *testing.T) {
	const run = 5 // words in a row that count as copied
	cases, err := loadCases("cases")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := loadLabels("clarity/labels.json", cases)
	if err != nil {
		t.Fatal(err)
	}
	prompt := strings.ToLower(strings.Join(strings.Fields(judge.ClarityPrompt), " "))
	for _, c := range cases {
		words := strings.Fields(strings.ToLower(c.Text))
		for i := range max(0, len(words)-run+1) {
			if s := strings.Join(words[i:i+run], " "); strings.Contains(prompt, s) {
				t.Errorf("the prompt and case %s both have %q", c.ID, s)
			}
		}
		for _, l := range labels[c.ID] {
			if strings.Contains(prompt, strings.ToLower(l.Quote)) {
				t.Errorf("the prompt has the labeled quote %q", l.Quote)
			}
		}
	}
}

func TestLoadLabelsRefusals(t *testing.T) {
	cases := []Case{testCase("ai-alpha", "likely_ai", "ai"), testCase("human-beta", "likely_human", "human")}
	const good = `{"case":"ai-alpha","kind":"figure_of_speech","quote":"runs on","plainer":"is"}`
	tests := []struct{ name, file, want string }{
		{"not JSON", `nope`, "invalid character"},
		{"no such case", `[{"case":"ai-gone","kind":"figure_of_speech","quote":"x","plainer":"y"}]`, "no such case"},
		{"a human case", `[{"case":"human-beta","kind":"figure_of_speech","quote":"runs on","plainer":"is"}]`, "false-alarm set"},
		{"unknown kind", `[{"case":"ai-alpha","kind":"jargon","quote":"runs on","plainer":"is"}]`, `unknown kind "jargon"`},
		{"no plainer wording", `[{"case":"ai-alpha","kind":"name_change","quote":"runs on"}]`, "no plainer"},
		{"a quote that is not there", `[{"case":"ai-alpha","kind":"name_change","quote":"sits","plainer":"is"}]`, "0 times"},
		{"a quote with two places", `[{"case":"ai-alpha","kind":"name_change","quote":"in","plainer":"is"}]`, "times, want once"},
		{"the second of two", `[` + good + `,` + good + `]`, "label 2 (ai-alpha): quote \"runs on\" overlaps"},
		{"good", `[` + good + `]`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "labels.json")
			if err := os.WriteFile(path, []byte(tt.file), 0o644); err != nil {
				t.Fatal(err)
			}
			labels, err := loadLabels(path, cases)
			if tt.want == "" {
				if err != nil || len(labels["ai-alpha"]) != 1 {
					t.Errorf("loadLabels() = %v, %v; want one label", labels, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("loadLabels() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestGradeSpots(t *testing.T) {
	const text = "The cache is a\nsafety net for the  slow disk. The disk is a net loss."
	labels := []label{{Kind: judge.KindNameChange, Quote: "a safety net", Plainer: "a fallback"}}
	tests := []struct {
		name     string
		findings []judge.ClarityFinding
		want     bool
	}{
		{"no finding", nil, false},
		{"the same words, another kind", []judge.ClarityFinding{finding("a safety net")}, true},
		{"more words", []judge.ClarityFinding{finding("is a safety net for the slow disk")}, true},
		{"a part of it", []judge.ClarityFinding{finding("net for the slow")}, true},
		{"the words next to it", []judge.ClarityFinding{finding("for the slow disk")}, false},
		{"another place", []judge.ClarityFinding{finding("a net loss")}, false},
		{"the second finding", []judge.ClarityFinding{finding("a net loss"), finding("safety")}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := gradeSpots(text, labels, tt.findings)
			if len(got) != 1 || got[0].Found != tt.want {
				t.Errorf("gradeSpots() = %+v, want found %v", got, tt.want)
			}
		})
	}
}

// TestSummarizeClarity: recall counts labeled spots, false alarms count
// only the human words, and the dropped share is over every finding.
func TestSummarizeClarity(t *testing.T) {
	found := func(hits ...bool) []spotResult {
		var out []spotResult
		for _, h := range hits {
			out = append(out, spotResult{Found: h})
		}
		return out
	}
	rows := []ClarityRow{
		{
			Variant: "a", Label: "likely_ai", Words: 500, Spots: found(true, false),
			Findings: []judge.ClarityFinding{finding("x"), finding("y")}, Dropped: 1,
			Attempts: 1, CostUSD: 0.5, LatencyMS: 100,
		},
		{
			Variant: "a", Label: "likely_ai", Words: 500, Spots: found(true, true),
			Findings: []judge.ClarityFinding{finding("x")}, Attempts: 2, CostUSD: 0.25, LatencyMS: 300,
		},
		{
			Variant: "a", Label: "likely_human", Words: 250,
			Findings: []judge.ClarityFinding{finding("z")}, Dropped: 1, Attempts: 1, LatencyMS: 200,
		},
		{Variant: "a", Label: "likely_human", Words: 250, Attempts: 1, LatencyMS: 200},
		{Variant: "b", Label: "likely_human", Words: 1, Findings: []judge.ClarityFinding{finding("z")}},
	}
	st := summarizeClarity(Arm{ID: "a"}, rows, []ErrRow{{Variant: "a"}, {Variant: "b"}})
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"rows", float64(st.Rows), 4},
		{"errors", float64(st.Errors), 1},
		{"retried", float64(st.Retried), 1},
		{"recall", st.Recall, 0.75},
		{"false alarms per 1000 words", st.FalseAlarms, 2},
		{"dropped share", st.DroppedShare, 2.0 / 6},
		{"cost", st.CostUSD, 0.75},
		{"p50", float64(st.LatencyP50), 200},
	} {
		if math.Abs(c.got-c.want) > 1e-9 {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if empty := summarizeClarity(Arm{ID: "none"}, rows, nil); !math.IsNaN(empty.Recall) {
		t.Errorf("recall of an arm with no rows = %v, want NaN", empty.Recall)
	}
}

// clarityOptions is a run of the clarity eval over a cases directory and a
// label file of its own: one labeled case, one human one, and one that is
// neither.
func clarityOptions(t *testing.T, fake *clarityFake) runOptions {
	t.Helper()
	dir := t.TempDir()
	write := func(name, id, label, bucket, passage string) {
		text := "---\nid: " + id + "\nlabel: " + label + "\nbucket: " + bucket + "\n---\n" + passage +
			strings.Repeat(" The build is green and the disk is full.", 3) + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "ai-alpha", "likely_ai", "ai", "Alpha is a rocket.")
	write("b.md", "human-beta", "likely_human", "human", "Beta is a boat.")
	write("c.md", "ai-gamma", "likely_ai", "ai", "Gamma has no label.")
	o := runOptions{
		casesDir: dir, clarity: true, labelsPath: filepath.Join(dir, "labels.json"),
		reps: 2, workers: 2, maxRounds: evalbatch.DefaultMaxRounds, split: "all",
		outDir: filepath.Join(dir, "run"), selectBackend: fake.selectBackend,
	}
	writeLabels(t, o, `[{"case":"ai-alpha","kind":"figure_of_speech","quote":"is a rocket","plainer":"is fast"}]`)
	return o
}

func writeLabels(t *testing.T, o runOptions, labels string) {
	t.Helper()
	if err := os.WriteFile(o.labelsPath, []byte(labels), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runClarityEval(t *testing.T, o runOptions) []ClarityRow {
	t.Helper()
	if err := run(o, progstatus.NewWriter(io.Discard, "clarity-eval-test")); err != nil {
		t.Fatal(err)
	}
	rows, err := readJSONL[ClarityRow](filepath.Join(o.outDir, "results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func readSummary(t *testing.T, o runOptions) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(o.outDir, "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestClarityRun runs the clarity eval through the shared batch: the
// default arm only, the labeled and the human case only, the dropped count
// saved with the answer, and a label edit that needs no new call.
func TestClarityRun(t *testing.T) {
	fake := &clarityFake{replies: map[string]string{
		"Alpha": `{"findings":[
			{"kind":"figure_of_speech","quote":"a rocket","problem":"p","plainer":"fast"},
			{"kind":"figure_of_speech","quote":"a comet","problem":"p","plainer":"fast"}],"summary":"s"}`,
		"Beta": `{"findings":[
			{"kind":"figure_of_speech","quote":"a boat","problem":"p","plainer":"slow"}],"summary":"s"}`,
	}}
	o := clarityOptions(t, fake)
	rows := runClarityEval(t, o)
	if len(rows) != 4 || fake.calls != 4 {
		t.Fatalf("%d rows from %d calls, want 4 from 4: two cases, two reps, one arm", len(rows), fake.calls)
	}
	alpha, beta := rows[0], rows[2]
	if alpha.ID != "ai-alpha" || alpha.Variant != clarityArm || alpha.Dropped != 1 ||
		len(alpha.Findings) != 1 || len(alpha.Spots) != 1 || !alpha.Spots[0].Found {
		t.Errorf("labeled row = %+v", alpha)
	}
	if beta.ID != "human-beta" || len(beta.Findings) != 1 || len(beta.Spots) != 0 {
		t.Errorf("human row = %+v", beta)
	}
	summary := readSummary(t, o)
	for _, want := range []string{
		"| ai-alpha | figure_of_speech | is a rocket | 2/2 |",
		"| human-beta | figure_of_speech | a boat | 2/2 |",
		"| 100% |", // recall
		"| 33% |",  // two of the six findings were dropped
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary.md lacks %q:\n%s", want, summary)
		}
	}

	report := o
	report.report = o.outDir
	if err := run(report, progstatus.NewWriter(io.Discard, "clarity-eval-test")); err != nil {
		t.Fatal(err)
	}
	if got := readSummary(t, o); got != summary {
		t.Errorf("-report wrote another summary:\n%s\nthe run wrote:\n%s", got, summary)
	}
	report.clarity = false
	if err := run(report, progstatus.NewWriter(io.Discard, "clarity-eval-test")); err == nil ||
		!strings.Contains(err.Error(), "the other eval") {
		t.Errorf("-report without -clarity = %v, want a refusal", err)
	}

	writeLabels(t, o, `[{"case":"ai-alpha","kind":"figure_of_speech","quote":"The disk is","plainer":"x"}]`)
	if err := run(o, progstatus.NewWriter(io.Discard, "clarity-eval-test")); err == nil {
		t.Fatal("a label whose quote is not in the case was taken")
	}
	writeLabels(t, o, `[{"case":"ai-alpha","kind":"figure_of_speech","quote":"Alpha","plainer":"x"}]`)
	if rows = runClarityEval(t, o); rows[0].Spots[0].Found {
		t.Errorf("row keeps the grade of the old label: %+v", rows[0].Spots)
	}
	if fake.calls != 4 {
		t.Errorf("a label edit made %d new calls, want none", fake.calls-4)
	}
}

// TestClarityRunRefusesVerdictDir: a run directory of one eval cannot be
// resumed as the other, since the saved answers came from another prompt.
func TestClarityRunRefusesVerdictDir(t *testing.T) {
	o := clarityOptions(t, &clarityFake{})
	runClarityEval(t, o)
	o.clarity, o.armIDs, o.filter = false, clarityArm, "a"
	o.selectBackend = newFakeLLM("fake").selectBackend
	err := run(o, progstatus.NewWriter(io.Discard, "clarity-eval-test"))
	if err == nil || !strings.Contains(err.Error(), "the judge prompt is") {
		t.Errorf("run() = %v, want a refusal naming the prompt", err)
	}
}

// TestClarityArmIsTheJudgeDefault: the eval's one arm is what the judge
// calls when nothing overrides it, with no request knob set.
func TestClarityArmIsTheJudgeDefault(t *testing.T) {
	arms, err := selectArms(clarityEval(nil).defaultArms)
	if err != nil {
		t.Fatal(err)
	}
	if len(arms) != 1 || arms[0].Model != llm.OpenRouterID(llm.DefaultModel) ||
		arms[0].Temperature != nil || arms[0].Effort != "" {
		t.Errorf("default arms = %+v, want one on %s", arms, llm.DefaultModel)
	}
}

// TestDryRunMakesNoCall: -dry counts the calls and prices them without a
// backend, for both evals.
func TestDryRunMakesNoCall(t *testing.T) {
	fake := &clarityFake{}
	o := clarityOptions(t, fake)
	o.dry = true
	o.selectBackend = func(llm.Options) (llm.Backend, error) {
		t.Error("the dry run selected a backend")
		return nil, errors.New("no backend in a dry run")
	}
	for _, clarity := range []bool{true, false} {
		o.clarity = clarity
		if err := run(o, progstatus.NewWriter(io.Discard, "clarity-eval-test")); err != nil {
			t.Errorf("clarity %v: %v", clarity, err)
		}
	}
	if fake.calls != 0 {
		t.Errorf("the dry run made %d calls", fake.calls)
	}
	if _, err := os.Stat(o.outDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the dry run made a run directory: %v", err)
	}

	var out bytes.Buffer
	cases := []Case{{Text: strings.Repeat("x", 2970)}, {Text: strings.Repeat("y", 2970)}}
	o = runOptions{reps: 5, workers: 1, maxRounds: 1}
	if err := printDry(&out, strings.Repeat("p", 2970), "haiku55", o, cases); err != nil {
		t.Fatal(err)
	}
	// Ten calls of 2,000 tokens in and 1,208 out, at $0.10 and $0.50 per million.
	const want = "10 calls, about 20000 input and 12080 output tokens, about $0.008"
	if !strings.Contains(out.String(), want) {
		t.Errorf("printDry() =\n%s\nwant it to contain %q", out.String(), want)
	}
}
