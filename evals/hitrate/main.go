// Command hitrate runs the vale span rules over a corpus of human text and
// prints how often each rule fires. A rule that fires on much human text is
// too wide, whatever it catches in model text.
//
//	go run ./evals/hitrate -files '^(hard-)?human-' evals/judge/cases
//	go run ./evals/hitrate -label "old posts" -before 2022-01-01 <folder>...
//	go run ./evals/hitrate -hits Humanizer.NounStack <folder>...   # the matched texts
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/mad01/humanizer/internal/rules"
)

func main() {
	label := flag.String("label", "Corpus", "name of the corpus, the heading of the report")
	files := flag.String("files", "", "only files whose name matches this regexp")
	before := flag.String("before", "", "only files whose frontmatter date is before this YYYY-MM-DD")
	hits := flag.String("hits", "", "print the matches of these comma-separated rule IDs, no table")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Stdout, options{
		label: *label, files: *files, before: *before, hits: splitIDs(*hits), folders: flag.Args(),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "hitrate:", err)
		os.Exit(1)
	}
}

type options struct {
	label   string
	files   string
	before  string
	hits    []string
	folders []string
}

func run(ctx context.Context, w io.Writer, o options) error {
	if len(o.folders) == 0 {
		return errors.New("name at least one folder of markdown files")
	}
	for _, id := range o.hits {
		if _, ok := rules.Get(id); !ok {
			return fmt.Errorf("-hits: no rule %q", id)
		}
	}
	f, err := parseFilter(o.files, o.before)
	if err != nil {
		return err
	}
	docs, err := loadCorpus(o.folders, f)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return errors.New("no markdown file in the folders passes the filters")
	}
	if err := detectAll(ctx, docs, o.hits); err != nil {
		return err
	}
	if len(o.hits) > 0 {
		writeHits(w, docs)
		return nil
	}
	writeReport(w, o.label, docs, packRules())
	return nil
}

// detectAll fills the findings of every document. The pack goes to a cache
// folder of its own, so a run from a branch leaves the user's pack alone. A
// vale warning fails the run: a rule vale skipped would count as a clean one.
func detectAll(ctx context.Context, docs []document, ruleIDs []string) error {
	cache, err := os.MkdirTemp("", "hitrate-*")
	if err != nil {
		return fmt.Errorf("make cache folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(cache) }()
	for i := range docs {
		findings, notes, err := rules.Detect(ctx, docs[i].text,
			rules.DetectOptions{CacheDir: cache, Rules: ruleIDs})
		if err != nil {
			return fmt.Errorf("%s: %w", docs[i].name, err)
		}
		if len(notes) > 0 {
			return fmt.Errorf("%s: %s", docs[i].name, strings.Join(notes, "; "))
		}
		docs[i].findings = findings
	}
	return nil
}

// packRules returns the rules a run without a profile loads.
func packRules() []rules.Rule {
	var out []rules.Rule
	for _, r := range rules.All() {
		if len(r.Profiles) == 0 {
			out = append(out, r)
		}
	}
	return out
}

// parseFilter reads the -files and -before flags. An empty flag filters nothing.
func parseFilter(files, before string) (filter, error) {
	var f filter
	if files != "" {
		re, err := regexp.Compile(files)
		if err != nil {
			return filter{}, fmt.Errorf("-files: %w", err)
		}
		f.name = re
	}
	if before != "" {
		date, err := time.Parse(time.DateOnly, before)
		if err != nil {
			return filter{}, fmt.Errorf("-before: %w", err)
		}
		f.before = date
	}
	return f, nil
}

// splitIDs splits a comma-separated flag value into rule IDs.
func splitIDs(value string) []string {
	var out []string
	for id := range strings.SplitSeq(value, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}
