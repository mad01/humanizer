package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mad01/humanizer/internal/rules"
	"github.com/mad01/humanizer/internal/voice"
)

// document is one text of the corpus.
type document struct {
	name  string
	text  string // without its frontmatter
	words int
	// findings is what the span rules report, set by detectAll.
	findings []rules.Finding
}

// filter selects files. A zero field selects every file.
type filter struct {
	name   *regexp.Regexp
	before time.Time
}

// loadCorpus reads the markdown files under folders that pass f, in path order.
func loadCorpus(folders []string, f filter) ([]document, error) {
	var docs []document
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !isMarkdown(path) {
				return err
			}
			if f.name != nil && !f.name.MatchString(d.Name()) {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			front, body := splitFrontmatter(string(data))
			if !f.before.IsZero() {
				date, err := frontmatterDate(front)
				if err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
				if !date.Before(f.before) {
					return nil
				}
			}
			docs = append(docs, document{name: d.Name(), text: body, words: voice.ReadWords(body)})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("read corpus: %w", err)
		}
	}
	return docs, nil
}

func isMarkdown(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".md" || ext == ".markdown"
}

// splitFrontmatter returns the lines between the opening and closing "---",
// and the text after them. A text without frontmatter is all body.
func splitFrontmatter(text string) (front, body string) {
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", text
	}
	front, body, ok = strings.Cut(rest, "\n---\n")
	if !ok {
		return "", text
	}
	return front, body
}

// frontmatterDate reads the day of the `date` key. A time after it is ignored.
func frontmatterDate(front string) (time.Time, error) {
	for line := range strings.SplitSeq(front, "\n") {
		value, ok := strings.CutPrefix(line, "date:")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		date, err := time.Parse(time.DateOnly, value[:min(len(value), len(time.DateOnly))])
		if err != nil {
			return time.Time{}, fmt.Errorf("frontmatter date: %w", err)
		}
		return date, nil
	}
	return time.Time{}, fmt.Errorf("the frontmatter has no date, which -before needs")
}
