package rules

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	aiSample = "../../testdata/ai_sample.md"
	// sentence27 is one sentence of 27 words: over the message and pr caps,
	// under the blog and doc ones.
	sentence27 = "When the build finishes and the service has restarted, open the settings page, " +
		"choose the account you want to connect and paste the token the provider issued.\n"
	// paragraph110 is one paragraph of 110 words in short sentences, so only
	// its length can trip a cap.
	paragraph110 = "The install step builds the binary and copies it into the local folder. " +
		"It signs the file, restarts the service and waits for the health check. " +
		"Then it reads the version endpoint and compares the answer with the commit it just built. " +
		"An old binary can keep running when the restart loses the race with the copy. " +
		"In that case the step restarts the service once more and checks again. " +
		"Only then does it write the stamp that the next run reads. " +
		"The stamp holds the hash of the folder, so a change elsewhere in the repo leaves it alone. " +
		"At the end it prints the version and the path.\n"
)

func TestParseProfileKinds(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		kinds   []ProfileKind
		want    Profile
		wantErr string
	}{
		{name: "any kind takes a text type", in: "message", want: ProfileMessage},
		{name: "any kind takes an STE profile", in: "procedure", want: ProfileProcedure},
		{name: "case and spaces", in: " PR ", kinds: []ProfileKind{KindText}, want: ProfilePR},
		{name: "blog", in: "blog", kinds: []ProfileKind{KindText}, want: ProfileBlog},
		{name: "doc", in: "doc", kinds: []ProfileKind{KindText}, want: ProfileDoc},
		{
			name:    "an STE profile where a text type is needed",
			in:      "procedure",
			kinds:   []ProfileKind{KindText},
			wantErr: "humanizer ste --profile procedure",
		},
		{
			name:    "a text type where an STE profile is needed",
			in:      "message",
			kinds:   []ProfileKind{KindSTE},
			wantErr: "humanizer detect --profile message",
		},
		{
			name:    "an unknown name lists the text types",
			in:      "email",
			kinds:   []ProfileKind{KindText},
			wantErr: `unknown profile "email" (want message, blog, doc or pr)`,
		},
		{
			name:    "an unknown name lists the STE profiles",
			in:      "email",
			kinds:   []ProfileKind{KindSTE},
			wantErr: `unknown profile "email" (want procedure or description)`,
		},
		{
			name:    "an unknown name lists every profile",
			in:      "email",
			wantErr: "(want procedure, description, message, blog, doc or pr)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseProfile(tt.in, tt.kinds...)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseProfile error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("ParseProfile = %q, %v; want %q, nil", got, err, tt.want)
			}
		})
	}
}

func TestDetectRejectsGlossaryWithTextProfile(t *testing.T) {
	_, _, err := Detect(context.Background(), "Delete it.\n", DetectOptions{
		CacheDir: t.TempDir(),
		Profile:  ProfileMessage,
		Glossary: []byte("swap: {}\n"),
	})
	if err == nil || !strings.Contains(err.Error(), "not with message") {
		t.Fatalf("Detect error = %v, want a glossary-needs-STE error", err)
	}
}

// detectShared runs Detect against a cache that several runs share, where
// detectText gives each run its own.
func detectShared(t *testing.T, cache, text string, opts DetectOptions) []Finding {
	t.Helper()
	opts.CacheDir = cache
	findings, _, err := Detect(context.Background(), text, opts)
	if err != nil {
		t.Fatalf("Detect with profile %q: %v", opts.Profile, err)
	}
	return findings
}

// TestTextProfileCaps pins what the text types are for: the same sentence and
// the same paragraph are too long in a message or a pull request and fine in
// a blog post, a doc, or a run without a profile. The runs share one cache
// and the one without a profile comes last, so a profile that changed the
// pack's own config would show there.
func TestTextProfileCaps(t *testing.T) {
	requireVale(t)
	cache := t.TempDir()
	tests := []struct {
		profile      Profile
		wantSentence string
		wantPara     string
	}{
		{
			profile:      ProfileMessage,
			wantSentence: "(27 words)",
			wantPara:     "(110 words)",
		},
		{profile: ProfilePR, wantSentence: "(27 words)", wantPara: "(110 words)"},
		{profile: ProfileBlog},
		{profile: ProfileDoc},
		{profile: ""},
	}
	for _, tt := range tests {
		t.Run("profile "+string(tt.profile), func(t *testing.T) {
			for _, c := range []struct{ rule, text, want string }{
				{"Humanizer.SentenceLength", sentence27, tt.wantSentence},
				{"Humanizer.ParagraphLength", paragraph110, tt.wantPara},
			} {
				got := detectShared(t, cache, c.text, DetectOptions{
					Profile: tt.profile,
					Rules:   []string{c.rule},
				})
				if c.want == "" {
					if len(got) != 0 {
						t.Errorf("%s fired: %+v", c.rule, got)
					}
					continue
				}
				if len(got) != 1 || !strings.Contains(got[0].Message, c.want) {
					t.Errorf("%s findings = %+v, want one with %q", c.rule, got, c.want)
				}
			}
		})
	}
}

// TestTextProfileCapBoundary checks every cap in the table against vale: a
// text of exactly the cap is quiet, one more word fires, and the message
// names the cap.
func TestTextProfileCapBoundary(t *testing.T) {
	requireVale(t)
	cache := t.TempDir()
	// sentences returns one paragraph of n words in sentences of up to size.
	sentences := func(n, size int) string {
		var b strings.Builder
		for i := range n {
			b.WriteString("word")
			if (i+1)%size == 0 || i == n-1 {
				b.WriteString(".")
			}
			b.WriteString(" ")
		}
		return b.String() + "\n"
	}
	const shortSentence = 10
	for _, spec := range Profiles(KindText) {
		t.Run(string(spec.Name), func(t *testing.T) {
			for _, c := range []struct {
				rule  string
				words int
				text  func(n int) string
			}{
				{
					"Humanizer.SentenceLength",
					spec.Caps.SentenceWords,
					func(n int) string { return sentences(n, n) },
				},
				{
					"Humanizer.ParagraphLength",
					spec.Caps.ParagraphWords,
					func(n int) string { return sentences(n, shortSentence) },
				},
			} {
				opts := DetectOptions{Profile: spec.Name, Rules: []string{c.rule}}
				if got := detectShared(t, cache, c.text(c.words), opts); len(got) != 0 {
					t.Errorf("%s at the cap of %d: %+v, want none", c.rule, c.words, got)
				}
				want := fmt.Sprintf("The %s profile allows %d.", spec.Name, c.words)
				got := detectShared(t, cache, c.text(c.words+1), opts)
				if len(got) != 1 || !strings.HasSuffix(got[0].Message, want) {
					t.Errorf("%s one over the cap: %+v, want one ending %q", c.rule, got, want)
				}
			}
		})
	}
}

// TestTextProfileRunsWholePack checks that a text type changes the two length
// rules and nothing else: on the AI sample every other finding is the one a
// run without a profile reports.
func TestTextProfileRunsWholePack(t *testing.T) {
	requireVale(t)
	others := func(profile Profile) []Finding {
		return slices.DeleteFunc(
			detectFixture(t, aiSample, DetectOptions{Profile: profile}),
			func(f Finding) bool {
				return f.RuleID == "Humanizer.SentenceLength" ||
					f.RuleID == "Humanizer.ParagraphLength"
			},
		)
	}
	want := others("")
	if len(want) == 0 {
		t.Fatal("the AI sample has no findings without a profile")
	}
	for _, spec := range Profiles(KindText) {
		if got := others(spec.Name); !slices.Equal(got, want) {
			t.Errorf("%s findings = %+v, want those of a run without a profile: %+v",
				spec.Name, got, want)
		}
	}
}

// TestReadmeProfileTable holds the caps and the whole-text limits in the
// README to the profile table.
func TestReadmeProfileTable(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("read README: %v", err)
	}
	for _, s := range Profiles(KindText) {
		row := fmt.Sprintf("| `%s` | %s | %d | %d | %s |",
			s.Name, s.Use, s.Caps.SentenceWords, s.Caps.ParagraphWords, s.Whole.Describe())
		if !strings.Contains(string(readme), row) {
			t.Errorf("README has no row %q", row)
		}
	}
}

// TestZeroCapKeepsRuleDefault keeps a cap nobody set out of the config: vale
// reads max = 0 as a rule that is switched off.
func TestZeroCapKeepsRuleDefault(t *testing.T) {
	ini, err := textValeIni(ProfileSpec{
		Name: "half",
		Kind: KindText,
		Caps: LengthCaps{SentenceWords: 12},
	})
	if err != nil {
		t.Fatalf("textValeIni: %v", err)
	}
	if got := string(ini); !strings.Contains(got, "Humanizer.SentenceLength[max] = 12\n") ||
		strings.Contains(got, "ParagraphLength") {
		t.Errorf("config = %s, want a max for SentenceLength only", got)
	}
}

func TestStatisticalProfile(t *testing.T) {
	budget := func(n int) *int { return &n }
	tests := []struct {
		name      string
		profile   string
		maxWords  *int
		want      Profile
		wantWords int
		wantErr   string
	}{
		{name: "no profile"},
		{
			name:      "message keeps its budget",
			profile:   "message",
			want:      ProfileMessage,
			wantWords: 120,
		},
		{
			name: "a lower budget", profile: "message", maxWords: budget(60),
			want: ProfileMessage, wantWords: 60,
		},
		{
			name: "a higher budget", profile: "message", maxWords: budget(300),
			want: ProfileMessage, wantWords: 300,
		},
		{name: "blog has none", profile: "blog", want: ProfileBlog},
		{
			name: "a budget with blog", profile: "blog", maxWords: budget(60),
			wantErr: "a word budget needs profile message, not blog",
		},
		{
			name: "a budget without a profile", maxWords: budget(60),
			wantErr: "a word budget needs profile message",
		},
		{
			name: "a budget of zero", profile: "message", maxWords: budget(0),
			wantErr: "at least 1, got 0",
		},
		{name: "an STE profile", profile: "procedure", wantErr: "procedure is an STE profile"},
		{name: "an unknown name", profile: "email", wantErr: "want message, blog, doc or pr"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := StatisticalProfile(tt.profile, tt.maxWords)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf(
						"StatisticalProfile error = %v, want it to contain %q",
						err,
						tt.wantErr,
					)
				}
				return
			}
			if err != nil || got.Name != tt.want || got.Whole.Words != tt.wantWords {
				t.Errorf("StatisticalProfile = %+v, %v; want %q with %d words",
					got, err, tt.want, tt.wantWords)
			}
		})
	}
	if spec, _ := ProfileMessage.Spec(); spec.Whole.Words != 120 {
		t.Errorf("a caller's budget changed the table: %d words", spec.Whole.Words)
	}
}

// TestWholeTextLimitsDescribe names every limit that is set, so a limit added
// to the struct and not to the listing shows here.
func TestWholeTextLimitsDescribe(t *testing.T) {
	tests := map[Profile]string{
		ProfileMessage: "at most 120 words, no headings or bold",
		ProfileBlog: "mean sentence length at most 18 words, nine in ten sentences at most 32 words, " +
			"at most 3 headings per 1000 words, no question headings, " +
			"no section ending of 6 words or fewer",
		ProfileDoc: "none",
		ProfilePR:  "none",
	}
	for p, want := range tests {
		if spec, _ := p.Spec(); spec.Whole.Describe() != want {
			t.Errorf("%s limits = %q, want %q", p, spec.Whole.Describe(), want)
		}
	}
}
