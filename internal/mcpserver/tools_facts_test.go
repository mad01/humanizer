package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/facts"
)

func TestHandleFactDiff(t *testing.T) {
	_, diff, err := handleFactDiff(context.Background(), nil, factDiffInput{
		Before: "It takes 5 ms.",
		After:  "It takes 6 ms.",
	})
	if err != nil {
		t.Fatalf("handleFactDiff: %v", err)
	}
	want := facts.Summary{FactsBefore: 1, FactsAfter: 1, Missing: 1, Added: 1}
	if diff.Summary != want {
		t.Errorf("summary = %+v, want %+v", diff.Summary, want)
	}

	_, _, err = handleFactDiff(context.Background(), nil, factDiffInput{After: "It takes 6 ms."})
	if err == nil || !strings.Contains(err.Error(), "before is required") {
		t.Errorf("error = %v, want it to ask for the before text", err)
	}
}
