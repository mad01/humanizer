package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mad01/thismoon/kit/llm"
)

// TestJudgeToolsRefuseAlike: humanizer_clarity is networked the way
// humanizer_judge is, so both refuse the same input with the same words,
// each under its own name. No case reaches a backend.
func TestJudgeToolsRefuseAlike(t *testing.T) {
	for _, name := range append([]string{"HUMANIZER_BACKEND", "HUMANIZER_MODEL"}, llm.ProviderEnv...) {
		t.Setenv(name, "")
	}
	tests := []struct {
		name string
		in   judgeInput
		want string
	}{
		{"no text", judgeInput{Text: " \n"}, "text is required"},
		{"no backend", judgeInput{Text: "a passage"}, "work without one"},
		{"unknown backend", judgeInput{Text: "a passage", Backend: "abacus"}, "abacus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, judgeErr := handleJudge(context.Background(), nil, tt.in)
			_, _, clarityErr := handleClarity(context.Background(), nil, tt.in)
			if judgeErr == nil || clarityErr == nil {
				t.Fatalf("judge error %v, clarity error %v; want both", judgeErr, clarityErr)
			}
			if !strings.Contains(clarityErr.Error(), tt.want) {
				t.Errorf("clarity error = %q, want it to contain %q", clarityErr, tt.want)
			}
			asClarity := strings.Replace(judgeErr.Error(), "humanizer_judge:", "humanizer_clarity:", 1)
			if clarityErr.Error() != asClarity {
				t.Errorf("clarity error = %q, judge error = %q", clarityErr, judgeErr)
			}
			if tt.name == "no backend" && !errors.Is(clarityErr, llm.ErrNoBackend) {
				t.Errorf("clarity error = %v, want ErrNoBackend", clarityErr)
			}
		})
	}
}
