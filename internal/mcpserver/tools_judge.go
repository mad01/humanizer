package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mad01/humanizer/internal/judge"
	"github.com/mad01/thismoon/kit/llm"
)

const judgeTimeout = 90 * time.Second

type judgeInput struct {
	Text    string `json:"text"              jsonschema:"the passage to judge; 50-2000 words works best"`
	Backend string `json:"backend,omitempty" jsonschema:"force an LLM backend (litellm, openrouter); default auto-detects from env"`
	Model   string `json:"model,omitempty"   jsonschema:"override the backend's default model id"`
}

func registerJudgeTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_judge",
		Description: "Judge a whole passage holistically with an LLM: does it read as machine-written? " +
			"Returns {verdict: likely_ai|likely_human|mixed, confidence, signals[], summary} plus the backend and model used. " +
			"This is the fuzzy complement to humanizer_detect (span rules) and humanizer_detect_statistical (sample metrics); the three cover disjoint failure modes, so run them together. " +
			"Feed whole sections or paragraphs, never isolated words; verdicts are advisory rewrite targets, not ground truth. " +
			"Calls out to a configured LLM provider (LITELLM_BASE_URL -> litellm on claude-haiku-5-5, else OPENROUTER_API_KEY -> openrouter on anthropic/claude-haiku-5.5), so it needs network egress and the provider env in the server's environment; " +
			"when it errors with no backend configured or a network denial, fall back to the `humanizer judge` CLI in a shell that has the key.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(true),
			ReadOnlyHint:  true,
		},
	}, handleJudge)

	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_clarity",
		Description: "Find the unclear spots in a passage with an LLM, each with a plainer wording to use instead. " +
			"Returns {findings[]{line, kind, quote, problem, plainer}, summary, notes?} plus the backend and model used. " +
			"Two kinds: " + clarityKindList() + ". figure_of_speech is a picture or idiom where a literal phrase says the same; name_change is one thing that gets a second name, so it reads as two things. " +
			"An empty findings list does not prove the passage clear: on the eval the mode finds about half of the unclear spots of each kind. A finding whose quote is not in the text is dropped and counted in notes. " +
			"It gives no AI/human verdict; that is humanizer_judge. " +
			"Run it on prose a person will read, after humanizer_detect and humanizer_detect_statistical, and not on fiction. Every finding is a suggestion the writer may decline. " +
			"Networked like humanizer_judge: same backend selection, same provider env, same egress; " +
			"when it errors with no backend configured or a network denial, fall back to the `humanizer judge --clarity` CLI in a shell that has the key.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(true),
			ReadOnlyHint:  true,
		},
	}, handleClarity)
}

func clarityKindList() string {
	names := make([]string, len(judge.ClarityKinds))
	for i, k := range judge.ClarityKinds {
		names[i] = string(k)
	}
	return strings.Join(names, ", ")
}

func handleJudge(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in judgeInput,
) (*mcp.CallToolResult, *judge.Verdict, error) {
	v, err := askJudge(ctx, "humanizer_judge", in, judge.Run)
	return nil, v, err
}

func handleClarity(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in judgeInput,
) (*mcp.CallToolResult, *judge.Clarity, error) {
	c, err := askJudge(ctx, "humanizer_clarity", in, judge.RunClarity)
	return nil, c, err
}

// askJudge runs one mode of the judge for tool: the same input check,
// backend selection, timeout and errors for both.
func askJudge[T any](
	ctx context.Context,
	tool string,
	in judgeInput,
	ask func(context.Context, llm.Backend, string) (*T, error),
) (*T, error) {
	if strings.TrimSpace(in.Text) == "" {
		return nil, fmt.Errorf("%s: text is required", tool)
	}
	b, err := judge.Select(in.Backend, in.Model)
	if err != nil {
		if errors.Is(err, llm.ErrNoBackend) {
			return nil, fmt.Errorf(
				"%s: %w; the deterministic tools (humanizer_detect, humanizer_detect_statistical) work without one",
				tool, err,
			)
		}
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	ctx, cancel := context.WithTimeout(ctx, judgeTimeout)
	defer cancel()
	res, err := ask(ctx, b, in.Text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	return res, nil
}
