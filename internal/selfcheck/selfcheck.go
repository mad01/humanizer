// Package selfcheck builds the check list behind `humanizer doctor`. Every
// check only reads: the style pack is compared, not extracted, and the judge's
// provider is never called.
package selfcheck

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mad01/humanizer/internal/judge"
	"github.com/mad01/humanizer/internal/rules"
	"github.com/mad01/thismoon/kit/doctor"
	"github.com/mad01/thismoon/kit/llm"
)

// valeProbeTimeout bounds `vale --version`, so a vale that hangs fails the
// check instead of hanging doctor.
const valeProbeTimeout = 5 * time.Second

// Checks returns the doctor checks for this machine's PATH and environment.
func Checks() []doctor.Check {
	return []doctor.Check{
		{Name: "vale", Run: checkVale},
		{Name: "style-pack-cache", Run: func(context.Context) error { return checkPack() }},
		{Name: "judge-backend", Run: func(context.Context) error { return checkJudge() }},
	}
}

func checkVale(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, valeProbeTimeout)
	defer cancel()
	s := rules.CheckStatus(ctx, rules.DetectOptions{})
	switch {
	case !s.Installed:
		return fmt.Errorf("%s; install with %s", s.Error, s.InstallHint)
	case s.Version == "":
		return fmt.Errorf("%s does not answer --version; reinstall vale %s",
			s.Binary, rules.ValeVersion)
	case !strings.Contains(s.Version, rules.ValeVersion):
		return doctor.Skip(fmt.Sprintf("%s, %s; the style pack is tested with %s",
			s.Binary, s.Version, rules.ValeVersion))
	}
	return doctor.Skip(s.Binary + ", " + s.Version)
}

// checkPack reports whether the next detect run finds the style pack it needs.
// A missing or drifted copy is fine as long as that run can write a new one.
func checkPack() error {
	dir, err := rules.DefaultCacheDir()
	if err != nil {
		return err
	}
	stale, total, err := rules.StalePackFiles(dir)
	if err != nil {
		return err
	}
	if stale == 0 {
		return doctor.Skip(fmt.Sprintf("%s, %d files up to date", dir, total))
	}
	if err := writable(dir); err != nil {
		return fmt.Errorf("%d of %d style pack files in %s are missing or out of date, "+
			"and a run cannot write them: %w", stale, total, dir, err)
	}
	return doctor.Skip(fmt.Sprintf("%s, the next run writes %d of %d files", dir, stale, total))
}

// writable reports whether files can be created at dir, or at its nearest
// existing parent when dir does not exist yet. It asks for the permission and
// creates nothing.
func writable(dir string) error {
	const writeAndSearch = 0x2 | 0x1 // W_OK | X_OK
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) && filepath.Dir(dir) != dir {
		return writable(filepath.Dir(dir))
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if err := syscall.Access(dir, writeAndSearch); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

// checkJudge reports which backend the judge would use. The judge is optional,
// so no backend is a note; one that is set but cannot be used fails.
func checkJudge() error {
	b, err := judge.Select("", "")
	if errors.Is(err, llm.ErrNoBackend) {
		return doctor.Skip("optional, " + err.Error())
	}
	if err != nil {
		return err
	}
	return doctor.Skip(fmt.Sprintf("%s, model %s, not contacted", b.Name(), b.Model()))
}
