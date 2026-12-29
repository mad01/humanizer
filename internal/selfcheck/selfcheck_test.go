package selfcheck

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mad01/humanizer/internal/rules"
	"github.com/mad01/thismoon/kit/doctor"
	"github.com/mad01/thismoon/kit/llm"
)

// sandbox gives the test an empty home, cache and judge environment, and a
// PATH that holds only a stand-in vale running script. An empty script leaves
// vale out. It returns the style pack directory, which does not exist yet.
func sandbox(t *testing.T, script string) (packDir string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if script != "" {
		body := "#!/bin/sh\n" + script + "\n"
		if err := os.WriteFile(filepath.Join(bin, "vale"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)
	t.Setenv("HUMANIZER_CACHE_DIR", filepath.Join(dir, "cache"))
	for _, name := range slices.Concat(llm.ProviderEnv, []string{"HUMANIZER_BACKEND", "HUMANIZER_MODEL"}) {
		t.Setenv(name, "")
	}
	return filepath.Join(dir, "cache", "vale")
}

const testedVale = "echo vale version " + rules.ValeVersion

func collect(t *testing.T) (doctor.Report, map[string]doctor.Result) {
	t.Helper()
	report := doctor.Collect(context.Background(), Checks())
	byName := make(map[string]doctor.Result, len(report.Checks))
	for _, r := range report.Checks {
		byName[r.Name] = r
	}
	return report, byName
}

func wantDetail(t *testing.T, r doctor.Result, status, detail string) {
	t.Helper()
	if r.Status != status || !strings.Contains(r.Detail, detail) {
		t.Errorf("result = %+v, want status %q and a detail containing %q", r, status, detail)
	}
}

func TestFreshMachinePassesAndWritesNothing(t *testing.T) {
	packDir := sandbox(t, testedVale)

	report, got := collect(t)

	if !report.OK {
		t.Errorf("report = %+v, want a pass with no cache and no judge", report)
	}
	wantDetail(t, got["style-pack-cache"], doctor.StatusSkipped, "the next run writes")
	wantDetail(t, got["judge-backend"], doctor.StatusSkipped, "optional")
	if _, err := os.Stat(filepath.Dir(packDir)); !os.IsNotExist(err) {
		t.Errorf("stat cache root = %v, want it still missing", err)
	}
}

func TestVale(t *testing.T) {
	tests := []struct {
		name, script, status, want string
	}{
		{"tested version", testedVale, doctor.StatusSkipped, rules.ValeVersion},
		{"other version", "echo vale version 1.0.0", doctor.StatusSkipped, "is tested with"},
		{"missing", "", doctor.StatusFail, "install with"},
		{"does not run", "exit 1", doctor.StatusFail, "does not answer --version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t, tc.script)
			_, got := collect(t)
			wantDetail(t, got["vale"], tc.status, tc.want)
		})
	}
}

func TestStylePackCache(t *testing.T) {
	packDir := sandbox(t, testedVale)
	if err := rules.EnsurePack(packDir); err != nil {
		t.Fatal(err)
	}
	_, got := collect(t)
	wantDetail(t, got["style-pack-cache"], doctor.StatusSkipped, "up to date")

	ini := filepath.Join(packDir, ".vale.ini")
	if err := os.WriteFile(ini, []byte("drifted"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, got = collect(t)
	wantDetail(t, got["style-pack-cache"], doctor.StatusSkipped, "the next run writes 1 of")
	if data, err := os.ReadFile(ini); err != nil || string(data) != "drifted" {
		t.Errorf("read %s = %q, %v; want doctor to leave it alone", ini, data, err)
	}
}

func TestStylePackCacheThatCannotBeWritten(t *testing.T) {
	packDir := sandbox(t, testedVale)
	// A file where the cache root belongs blocks every user, root included.
	if err := os.WriteFile(filepath.Dir(packDir), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	report, got := collect(t)

	if report.OK {
		t.Error("report.OK = true, want a failure")
	}
	wantDetail(t, got["style-pack-cache"], doctor.StatusFail, "cannot write")
}

func TestJudgeBackend(t *testing.T) {
	t.Run("configured, key not printed", func(t *testing.T) {
		sandbox(t, testedVale)
		t.Setenv("OPENROUTER_API_KEY", "s3cret")
		_, got := collect(t)
		wantDetail(t, got["judge-backend"], doctor.StatusSkipped, "openrouter")
		if strings.Contains(got["judge-backend"].Detail, "s3cret") {
			t.Errorf("detail %q leaks the key", got["judge-backend"].Detail)
		}
	})
	t.Run("set to a backend that does not exist", func(t *testing.T) {
		sandbox(t, testedVale)
		t.Setenv("HUMANIZER_BACKEND", "nope")
		_, got := collect(t)
		wantDetail(t, got["judge-backend"], doctor.StatusFail, `unknown backend "nope"`)
	})
}
