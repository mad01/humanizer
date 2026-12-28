package judge

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// clarityText names one buffer twice and wraps a figure of speech over two
// lines. Each line's number is its place in the text.
const clarityText = `The importer puts each row in the buffer.

The basin holds 500 rows, and a worker empties the
basin every second. The pool size is a dial
worth turning.`

func clarityJSON(findings ...ClarityFinding) string {
	if findings == nil {
		findings = []ClarityFinding{}
	}
	data, err := json.Marshal(map[string]any{"findings": findings, "summary": "a summary"})
	if err != nil {
		panic(err) // plain structs always marshal
	}
	return string(data)
}

func figure(quote string) ClarityFinding {
	return ClarityFinding{
		Kind: KindFigureOfSpeech, Quote: quote, Problem: "a picture", Plainer: "literal words",
	}
}

func nameChange(quote, first string) ClarityFinding {
	return ClarityFinding{
		Kind: KindNameChange, Quote: quote, Problem: "a second name", Plainer: first,
	}
}

func TestRunClarity(t *testing.T) {
	good := clarityJSON(figure("a dial worth turning"))
	tests := []struct {
		name      string
		replies   []string
		wantCalls int
		want      []string // each finding as "line quote", in order
		wantNotes []string
		wantErr   string
	}{
		{
			name:      "a quote over a line wrap",
			replies:   []string{good},
			wantCalls: 1,
			want:      []string{"4 a dial worth turning"},
		},
		{
			name:      "fenced JSON",
			replies:   []string{"```json\n" + good + "\n```"},
			wantCalls: 1,
			want:      []string{"4 a dial worth turning"},
		},
		{
			name:      "no findings is a valid answer",
			replies:   []string{clarityJSON()},
			wantCalls: 1,
			want:      []string{},
		},
		{
			name:      "a line from the model is not used",
			replies:   []string{strings.Replace(good, `"line":0`, `"line":99`, 1)},
			wantCalls: 1,
			want:      []string{"4 a dial worth turning"},
		},
		{
			name: "findings come back in the order of the text",
			replies: []string{
				clarityJSON(figure("a dial"), nameChange("The basin", "the buffer")),
			},
			wantCalls: 1,
			want:      []string{"3 The basin", "4 a dial"},
		},
		{
			name: "an invented quote is dropped and counted",
			replies: []string{
				clarityJSON(figure("a lever worth pulling"), figure("a dial worth turning")),
			},
			wantCalls: 1,
			want:      []string{"4 a dial worth turning"},
			wantNotes: []string{"1 finding dropped: its quote is not in the text"},
		},
		{
			name: "only invented quotes",
			replies: []string{
				clarityJSON(figure("a lever"), figure("A dial worth turning")),
			},
			wantCalls: 1,
			want:      []string{},
			wantNotes: []string{"2 findings dropped: their quotes are not in the text"},
		},
		{
			name:      "broken JSON, then a good reply",
			replies:   []string{"Here are the unclear spots:", good},
			wantCalls: 2,
			want:      []string{"4 a dial worth turning"},
		},
		{
			name:      "broken JSON twice",
			replies:   []string{"no", "still no"},
			wantCalls: 2,
			wantErr:   "broke the JSON contract twice",
		},
		{
			name:      "no findings list is a broken contract, not a clear text",
			replies:   []string{`{"summary":"fine"}`, `{"findings":null,"summary":"fine"}`},
			wantCalls: 2,
			wantErr:   "no findings list",
		},
		{
			name: "an unknown kind",
			replies: []string{
				strings.Replace(good, string(KindFigureOfSpeech), "jargon", 1),
				strings.Replace(good, string(KindFigureOfSpeech), "jargon", 1),
			},
			wantCalls: 2,
			wantErr:   `finding 1: invalid kind "jargon"`,
		},
		{
			name:      "an empty quote",
			replies:   []string{clarityJSON(figure(" ")), clarityJSON(figure(" "))},
			wantCalls: 2,
			wantErr:   "empty quote",
		},
		{
			name:      "no plainer wording, then a good reply",
			replies:   []string{clarityJSON(nameChange("The basin", "")), good},
			wantCalls: 2,
			want:      []string{"4 a dial worth turning"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := &scriptedBackend{replies: tt.replies}
			got, err := RunClarity(context.Background(), b, clarityText)
			if b.calls != tt.wantCalls {
				t.Errorf("Complete calls = %d, want %d", b.calls, tt.wantCalls)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("RunClarity() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("RunClarity() error = %v", err)
			}
			if spots := spotsOf(got.Findings); !slices.Equal(spots, tt.want) {
				t.Errorf("findings = %q, want %q", spots, tt.want)
			}
			if got.Findings == nil {
				t.Error("Findings is nil, so its JSON is null and not []")
			}
			if !slices.Equal(got.Notes, tt.wantNotes) {
				t.Errorf("notes = %q, want %q", got.Notes, tt.wantNotes)
			}
			if got.Summary != "a summary" || got.Backend != "scripted" || got.Model != "test-model" {
				t.Errorf("summary, backend, model = %q, %q, %q", got.Summary, got.Backend, got.Model)
			}
		})
	}
}

func spotsOf(findings []ClarityFinding) []string {
	spots := []string{}
	for _, f := range findings {
		spots = append(spots, fmt.Sprintf("%d %s", f.Line, f.Quote))
	}
	return spots
}

func TestRunClarityEmptyText(t *testing.T) {
	b := &scriptedBackend{replies: []string{clarityJSON()}}
	if _, err := RunClarity(context.Background(), b, " \n"); err == nil {
		t.Fatal("RunClarity() with empty text should fail")
	}
	if b.calls != 0 {
		t.Errorf("Complete calls = %d, want 0", b.calls)
	}
}

// TestPlaceRepeatedQuote: a quote that is in the text more than once gets
// the line of the place the finding means.
func TestPlaceRepeatedQuote(t *testing.T) {
	tests := []struct {
		name string
		text string
		in   []ClarityFinding
		want []string
	}{
		{
			name: "one finding gets the first place",
			text: "one\nthe dial\ntwo\nthe dial",
			in:   []ClarityFinding{figure("the dial")},
			want: []string{"2 the dial"},
		},
		{
			name: "two findings with one quote get a place each",
			text: "one\nthe dial\ntwo\nthe dial",
			in:   []ClarityFinding{figure("the dial"), figure("the dial")},
			want: []string{"2 the dial", "4 the dial"},
		},
		{
			name: "a repeat with no place left stays at the first",
			text: "one\nthe dial",
			in:   []ClarityFinding{figure("the dial"), figure("the dial")},
			want: []string{"2 the dial", "2 the dial"},
		},
		{
			name: "two kinds can share a place",
			text: "the buffer\nthe basin\nthe basin",
			in:   []ClarityFinding{figure("the basin"), nameChange("the basin", "the buffer")},
			want: []string{"2 the basin", "2 the basin"},
		},
		{
			name: "a name change is after the first name",
			text: "the basin of the sink\nThe buffer is full.\nthe basin is full",
			in:   []ClarityFinding{nameChange("the basin", "the buffer")},
			want: []string{"3 the basin"},
		},
		{
			name: "a first name that is not in the text changes nothing",
			text: "one\nthe basin\nthe basin",
			in:   []ClarityFinding{nameChange("the basin", "the bucket")},
			want: []string{"2 the basin"},
		},
		{
			name: "whole words win over a part of a word",
			text: "the poolside\nthe pool",
			in:   []ClarityFinding{figure("the pool")},
			want: []string{"2 the pool"},
		},
		{
			name: "a part of a word is still a substring",
			text: "one\nthe poolside",
			in:   []ClarityFinding{figure("the pool")},
			want: []string{"2 the pool"},
		},
		{
			name: "any whitespace, and letters of more than one byte",
			text: "é\tü\r\n\r\n  “a dial\r\n\tworth” ö",
			in:   []ClarityFinding{figure("“a  dial worth” ö")},
			want: []string{"3 “a  dial worth” ö"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, dropped := newPassage(tt.text).place(tt.in)
			if dropped != 0 {
				t.Errorf("dropped = %d, want 0", dropped)
			}
			if spots := spotsOf(got); !slices.Equal(spots, tt.want) {
				t.Errorf("findings = %q, want %q", spots, tt.want)
			}
		})
	}
}

// TestClarityPromptCarriesTheContract pins the parts of the prompt the
// result depends on. Without them the model still answers in the right
// shape, so no other test would catch the loss.
func TestClarityPromptCarriesTheContract(t *testing.T) {
	want := []string{
		"single JSON object and nothing else",
		"An empty findings list is a valid answer",
		"You do not have to find something",
		"These are not figures of speech",
		"A term of art",
		"garbage collection",
		`Fill in "names" first`,
		"put the first name in place of the second",
		"These are not name changes",
		"A different name for a different thing",
		"A description of the thing",
		"Two phrases that share their main word",
		"code spans, code blocks or quotations",
		"Fiction, essays and quoted speech keep their figures of speech",
		"character by character",
		"Four worked examples",
		`{"names": [], "findings": [], "summary": "The passage is clear."}`,
	}
	for _, kind := range ClarityKinds {
		want = append(want, fmt.Sprintf("Kind %q:", kind))
	}
	for _, s := range want {
		if !strings.Contains(ClarityPrompt, s) {
			t.Errorf("ClarityPrompt is missing %q", s)
		}
	}
}

// TestClarityPromptExamplesKeepTheContract runs the prompt's own worked
// examples through the parser and the quote check: an example that breaks
// the contract would teach the model to.
func TestClarityPromptExamplesKeepTheContract(t *testing.T) {
	_, examples, ok := strings.Cut(ClarityPrompt, "worked examples:")
	if !ok {
		t.Fatal("ClarityPrompt has no worked examples")
	}
	count := 0
	for _, example := range strings.Split(examples, "\n\nPassage: ")[1:] {
		text, reply, ok := strings.Cut(example, "\nReply: ")
		if !ok {
			t.Fatalf("example without a reply: %q", example)
		}
		reply, _, _ = strings.Cut(reply, "\n")
		got, err := RunClarity(context.Background(), &scriptedBackend{replies: []string{reply}}, text)
		if err != nil {
			t.Fatalf("example %q: %v", text, err)
		}
		if got.Dropped != 0 {
			t.Errorf("example %q: %d quotes are not in the passage", text, got.Dropped)
		}
		count++
	}
	if count != 4 {
		t.Errorf("found %d worked examples, want 4", count)
	}
}
