package mcpserver

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mad01/humanizer/internal/facts"
)

type factDiffInput struct {
	Before string `json:"before" jsonschema:"the text before the rewrite"`
	After  string `json:"after"  jsonschema:"the text after the rewrite"`
}

func registerFactTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "humanizer_fact_diff",
		Description: "Compare a text before and after a rewrite and list the hard facts that went missing or were added. Hard facts are numbers, dates and times, URLs, email addresses, code, quotes of four words or more, and names. " +
			"Call it after any rewrite, then restore each missing fact or say why it went. An added number is an invented one until you know its source. " +
			"Returns missing[] and added[], each with kind, value, before_count and after_count, plus the line in the before text for a missing fact, and a summary. " +
			"A fact that stood twice and now stands once is missing too. The check compares facts, not meaning: a changed claim with the same facts in it passes. Offline and deterministic.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: new(false),
			ReadOnlyHint:  true,
		},
	}, handleFactDiff)
}

func handleFactDiff(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in factDiffInput,
) (*mcp.CallToolResult, facts.Diff, error) {
	if strings.TrimSpace(in.Before) == "" {
		return nil, facts.Diff{}, errors.New("humanizer_fact_diff: before is required")
	}
	return nil, facts.Compare(in.Before, in.After), nil
}
