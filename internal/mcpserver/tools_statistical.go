package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mad01/humanizer/internal/rules"
	"github.com/mad01/humanizer/internal/voice"
)

type detectStatisticalInput struct {
	Text     string `json:"text"                jsonschema:"the text to scan for statistical AI-writing signals; 200+ words gives the most reliable verdict"`
	Profile  string `json:"profile,omitempty"   jsonschema:"experimental: the type of text: message, blog, doc or pr. Adds that type's limits on the text as a whole and reads the text as markdown, so frontmatter, fenced code, headings and list lines are not prose. Empty runs the checks every text gets"`
	MaxWords *int   `json:"max_words,omitempty" jsonschema:"experimental: the word budget, list lines and headings included, in place of the profile's own; needs profile message"`
}

type statFinding struct {
	RuleID    string  `json:"rule_id"`
	RuleName  string  `json:"rule_name"`
	Category  string  `json:"category"`
	Severity  string  `json:"severity"`
	Metric    string  `json:"metric"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Message   string  `json:"message"`
}

type detectStatisticalOutput struct {
	Findings    []statFinding `json:"findings"`
	Profile     voice.Profile `json:"profile"                jsonschema:"the voice profile of the text"`
	TextProfile rules.Profile `json:"text_profile,omitempty" jsonschema:"the text-type profile that ran; absent for a run without one"`
	Summary     rules.Summary `json:"summary"`
	Engine      string        `json:"engine"`
}

func registerStatisticalTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_detect_statistical",
		Description: "Scan text for statistical AI-writing signals that span-based rules miss: robotically uniform sentence length, low contraction rate, missing semicolons in long text, heading-heavy outline scaffolding, and anaphora (3+ consecutive sentences with the same opening word). Also applies the house style on em-dashes: any in short text, or a high density in longer text. " +
			"Complements humanizer_detect (Vale span rules). Run both for full coverage. " +
			"Returns findings (rule_id, severity, metric, value, threshold, message) plus the full voice profile the checks were computed from. " +
			"Most checks gate on a minimum sample size, so very short snippets return few or no findings. " +
			"To check one type of text (experimental), pass the same profile as to humanizer_detect. It adds limits on the text as a whole: " + wholeTextLimits() + ".",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(false),
			ReadOnlyHint:  true,
		},
	}, handleDetectStatistical)
}

// wholeTextLimits lists the whole-text limits of each text-type profile for a
// tool description.
func wholeTextLimits() string {
	var out []string
	for _, p := range rules.Profiles(rules.KindText) {
		out = append(out, fmt.Sprintf("%s (%s)", p.Name, p.Whole.Describe()))
	}
	return strings.Join(out, ", ")
}

func handleDetectStatistical(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in detectStatisticalInput,
) (*mcp.CallToolResult, detectStatisticalOutput, error) {
	if strings.TrimSpace(in.Text) == "" {
		return nil, detectStatisticalOutput{}, fmt.Errorf(
			"humanizer_detect_statistical: text is required",
		)
	}
	spec, err := rules.StatisticalProfile(in.Profile, in.MaxWords)
	if err != nil {
		return nil, detectStatisticalOutput{}, fmt.Errorf("humanizer_detect_statistical: %w", err)
	}
	findings, profile := voice.CheckText(in.Text, spec)
	out := detectStatisticalOutput{
		Findings:    make([]statFinding, 0, len(findings)),
		Profile:     profile,
		TextProfile: spec.Name,
		Engine:      "statistical",
	}
	sum := rules.NewSummary()
	for _, f := range findings {
		out.Findings = append(out.Findings, statFinding{
			RuleID:    f.RuleID,
			RuleName:  f.Name,
			Category:  f.Category,
			Severity:  f.Severity,
			Metric:    f.Metric,
			Value:     f.Value,
			Threshold: f.Threshold,
			Message:   f.Message,
		})
		sum.Add(f.Severity, f.Category, f.RuleID)
	}
	out.Summary = sum
	return nil, out, nil
}
