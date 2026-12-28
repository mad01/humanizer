package rules

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestRulesFireOnTheirBeforeExamples runs every rule's documented
// before-example through Detect and asserts the rule fires on it. This is
// the parity gate between what `rules explain` shows users and what the
// pack actually detects — a rule whose own example passes clean is dead
// weight or a regex bug (the \b-wrap gotcha in CLAUDE.md silently killed
// four rules before this gate existed). An STE rule runs under its first
// profile; the generated STE.Glossary rule has no embedded file and is
// covered by TestGlossaryRuleFires instead.
func TestRulesFireOnTheirBeforeExamples(t *testing.T) {
	if _, err := exec.LookPath("vale"); err != nil {
		t.Skip("vale not installed")
	}
	cacheDir := t.TempDir()
	for _, r := range All() {
		t.Run(r.ID, func(t *testing.T) {
			if r.File == "" {
				t.Skip("generated rule, covered by TestGlossaryRuleFires")
			}
			if strings.TrimSpace(r.Before) == "" {
				t.Fatalf("%s has no before example", r.ID)
			}
			opts := DetectOptions{CacheDir: cacheDir, Rules: []string{r.ID}}
			if len(r.Profiles) > 0 {
				opts.Profile = Profile(r.Profiles[0])
			}
			findings, notes, err := Detect(context.Background(), dedent(r.Before)+"\n", opts)
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if len(notes) > 0 {
				t.Errorf("vale warned, want a run without a skipped rule: %q", notes)
			}
			if len(findings) == 0 {
				t.Fatalf("%s did not fire on its own before example:\n%s", r.ID, r.Before)
			}
		})
	}
}

// TestDashesAreErrorLevel pins the severity the humanizer-gate mod holds on:
// one em dash, or a double hyphen standing in for one, in a PR body has to
// surface as an error-level finding.
func TestDashesAreErrorLevel(t *testing.T) {
	if _, err := exec.LookPath("vale"); err != nil {
		t.Skip("vale not installed")
	}
	tests := []struct{ rule, text string }{
		{"Humanizer.EmDashOveruse", "The build is fast — most runs finish in seconds.\n"},
		{"Humanizer.DashSubstitute", "The build is fast -- most runs finish in seconds.\n"},
	}
	cacheDir := t.TempDir()
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			opts := DetectOptions{CacheDir: cacheDir, MinSeverity: "error"}
			findings, _, err := Detect(context.Background(), tt.text, opts)
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			for _, f := range findings {
				if f.RuleID == tt.rule {
					return
				}
			}
			t.Fatalf("no error-level %s finding in %+v", tt.rule, findings)
		})
	}
}

// TestArtifactRulesStopAtTokenEnd covers the nonword rules, which get no word
// boundary from vale: each fires on the tokens it names, also where they are
// run together, and stays quiet when one only starts a longer token.
func TestArtifactRulesStopAtTokenEnd(t *testing.T) {
	requireVale(t)
	tests := []struct {
		rule  string
		fires []string
		quiet []string
	}{
		{
			rule: "Humanizer.AssistantArtifacts",
			fires: []string{
				`It grew grok_render_citation_card_json={"cardIds":["a1"]} fast.`,
				"It grew grok_card fast.",
				"See ppl-ai-file-upload.s3.amazonaws.com/web/a.pdf for it.",
				`Then :::writing{variant="standard"} came.`,
			},
			quiet: []string{
				"The grok_cards table and grok_render_citation_card_jsonl are ours.",
				"The ppl-ai-file-uploader and ppl-ai-file-upload-helper tools run.",
				"The :::writings block is ours.",
			},
		},
		{
			rule: "Humanizer.ChatGPTArtifacts",
			fires: []string{
				"It grew [oai_citation:0‡source](https://example.com) fast.",
				"It grew oai_citation:‡source fast.",
				"It grew [oai_citation_attribution:0‡source](https://example.com) fast.",
				"It grew citeturn0search1turn0news2 fast.",
				`It grew ({"attribution":{"attributableIndex":"0-1"}}) fast.`,
			},
			quiet: []string{
				"The oai_citations table is ours.",
				"The attributableIndexes field is ours.",
			},
		},
		{
			rule: "Humanizer.DashSubstitute",
			fires: []string{
				"The build is fast--most runs finish in seconds.",
				"The build--a state-of-the-art one--is fast.",
				"The build is well-known--state-of-the-art, even.",
			},
			quiet: []string{
				"The host is xn--bcher-kva.example today.",
				"The class is card__title--active today.",
				"The class is card--is_active today.",
			},
		},
		{
			rule: "Humanizer.UTMParameters",
			fires: []string{
				"See https://example.com/r?utm_source=chatgpt.com.",
				"See https://example.com/r?a=1&utm_source=chatgpt&b=2 for it.",
				"See https://example.com/r?utm_source=openai for it.",
				"See https://example.com/r?utm_source=openai.com for it.",
			},
			quiet: []string{
				"See https://example.com/r?utm_source=chatgpt.community for it.",
				"See https://example.com/r?utm_source=openair for it.",
				"See https://example.com/r?utm_source=openai-forum for it.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			opts := DetectOptions{Rules: []string{tt.rule}}
			for _, text := range tt.fires {
				if got := detectText(t, text+"\n", opts); len(got) == 0 {
					t.Errorf("no finding in %q", text)
				}
			}
			for _, text := range tt.quiet {
				if got := detectText(t, text+"\n", opts); len(got) != 0 {
					t.Errorf("findings in %q: %+v", text, got)
				}
			}
		})
	}
}

// TestVibrantReportedOnce keeps the word in one rule, the promotional one.
func TestVibrantReportedOnce(t *testing.T) {
	requireVale(t)
	got := ruleIDs(detectText(t, "It is a vibrant town.\n", DetectOptions{}))
	if !slices.Equal(got, []string{"Humanizer.PromotionalVocab"}) {
		t.Errorf("rules = %q, want only Humanizer.PromotionalVocab", got)
	}
}

// dedent strips the common leading indentation that multi-line YAML block
// examples carry after metadata parsing, so markdown constructs like
// headings sit at column zero the way they would in a real document.
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	margin := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		if margin < 0 || indent < margin {
			margin = indent
		}
	}
	if margin <= 0 {
		return s
	}
	for i, l := range lines {
		if len(l) >= margin {
			lines[i] = l[margin:]
		}
	}
	return strings.Join(lines, "\n")
}
