package rules

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// TestAllGetConcurrent exercises the sync.Once-guarded lazy init under
// heavy concurrent access. If the load path were unsynchronized,
// go test -race would flag a write race on loadedRules / loadedByID.
func TestAllGetConcurrent(t *testing.T) {
	const goroutines = 32
	const iterations = 100

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				rs := All()
				if len(rs) == 0 {
					t.Errorf("All() returned empty")
					return
				}
				if _, ok := Get(rs[0].ID); !ok {
					t.Errorf("Get(%q) failed", rs[0].ID)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// TestEnsurePackConcurrent exercises the per-destDir sync.Once in
// EnsurePack. Two concurrent callers to the same dest must serialise
// without racing on mkdir/write.
func TestEnsurePackConcurrent(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "vale")

	const goroutines = 16
	errs := make(chan error, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			errs <- EnsurePack(dest)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("EnsurePack: %v", err)
		}
	}
}

// TestDetectProfilesConcurrent runs two text types and the plain pack at the
// same time on a fresh cache they share. Each run must see its own cap: the
// sentence is too long for a message and fine for the other two.
func TestDetectProfilesConcurrent(t *testing.T) {
	requireVale(t)
	cache := filepath.Join(t.TempDir(), "vale")
	want := map[Profile]int{ProfileMessage: 1, ProfileDoc: 0, "": 0}

	const rounds = 4
	errs := make(chan error, rounds*len(want))
	var wg sync.WaitGroup
	for range rounds {
		for profile, n := range want {
			wg.Go(func() {
				got, _, err := Detect(context.Background(), sentence27, DetectOptions{
					CacheDir: cache,
					Profile:  profile,
					Rules:    []string{"Humanizer.SentenceLength"},
				})
				if err == nil && len(got) != n {
					err = fmt.Errorf("%d findings, want %d", len(got), n)
				}
				if err != nil {
					errs <- fmt.Errorf("profile %q: %w", profile, err)
				}
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
