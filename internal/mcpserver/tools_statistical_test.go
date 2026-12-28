package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/rules"
)

// message130 is 130 prose words: over the word budget of the message profile.
var message130 = strings.Repeat("The build is green and the new version is out. ", 13)

func TestHandleDetectStatisticalProfile(t *testing.T) {
	budget := func(n int) *int { return &n }
	tests := []struct {
		name       string
		in         detectStatisticalInput
		wantBudget float64 // the threshold of the WordBudget finding, 0 for none
		wantErr    string
	}{
		{name: "no profile has no budget"},
		{name: "message", in: detectStatisticalInput{Profile: "message"}, wantBudget: 120},
		{
			name:       "a lower budget",
			in:         detectStatisticalInput{Profile: "message", MaxWords: budget(80)},
			wantBudget: 80,
		},
		{
			name: "a higher budget",
			in:   detectStatisticalInput{Profile: "message", MaxWords: budget(130)},
		},
		{name: "pr has no budget", in: detectStatisticalInput{Profile: "pr"}},
		{
			name:    "a budget with doc",
			in:      detectStatisticalInput{Profile: "doc", MaxWords: budget(80)},
			wantErr: "needs profile message, not doc",
		},
		{
			name:    "a budget without a profile",
			in:      detectStatisticalInput{MaxWords: budget(80)},
			wantErr: "needs profile message",
		},
		{
			name:    "a budget of zero",
			in:      detectStatisticalInput{Profile: "message", MaxWords: budget(0)},
			wantErr: "at least 1, got 0",
		},
		{
			name:    "an STE profile",
			in:      detectStatisticalInput{Profile: "procedure"},
			wantErr: "procedure is an STE profile",
		},
		{
			name:    "an unknown profile",
			in:      detectStatisticalInput{Profile: "email"},
			wantErr: "unknown profile",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.in.Text = message130
			_, out, err := handleDetectStatistical(context.Background(), nil, tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("handleDetectStatistical: %v", err)
			}
			if out.TextProfile != rules.Profile(tt.in.Profile) {
				t.Errorf("text profile = %q, want %q", out.TextProfile, tt.in.Profile)
			}
			if out.Summary.Total != len(out.Findings) {
				t.Errorf("summary total = %d, want %d", out.Summary.Total, len(out.Findings))
			}
			var got float64
			for _, f := range out.Findings {
				if f.RuleID == "Humanizer.WordBudget" {
					got = f.Threshold
				}
			}
			if got != tt.wantBudget {
				t.Errorf("budget that fired = %v, want %v; findings %+v",
					got, tt.wantBudget, out.Findings)
			}
		})
	}
}
