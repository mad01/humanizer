package facts

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A line between these lengths was wrapped by an editor, so the next line goes
// on with its sentence. After a shorter or a longer one the break is meant.
const (
	minWrapped = 50
	maxWrapped = 120
)

// These bound how many bytes a check reads around one word, so a long line
// costs no more than a short one.
const (
	maxAbbreviation = 10 // the longest one, with the character in front of it
	maxMarker       = 40 // quote marks, a list marker, a checkbox and an emoji
)

var (
	reToken = regexp.MustCompile(
		`(?:(?:~|\.{1,2})?/)?[\p{L}\p{N}_]+(?:(?:[.-]|/\.{0,2})[\p{L}\p{N}_]+)*/?`)
	// rePlainTail is what hyphens add to an identifier: "S3-compatible".
	rePlainTail = regexp.MustCompile(`(?:-\p{Lu}?\p{Ll}+)+$`)
	reVersion   = regexp.MustCompile(`^[vV]?\d+(?:\.\d+)*$`)
	// reDigitFirst is a token that starts with a digit and is more than a
	// number with a unit: a hash, "1.x" or "1.0.0-rc1".
	reDigitFirst = regexp.MustCompile(`^\d[\d.]*(?:-?\p{L}+\.?\d|\.\p{L})`)
	// reMixed is a digit right behind a letter ("S3"), or behind capitals and
	// a hyphen ("MAD-12").
	reMixed  = regexp.MustCompile(`\p{L}\d|\p{Lu}{2,}-\d`)
	reDotted = regexp.MustCompile(`[\p{L}\p{N}]{2,}\.\p{L}`)

	reWord    = regexp.MustCompile(`\p{L}[\p{L}\p{M}]*(?:'\p{L}+)*`)
	reAcronym = regexp.MustCompile(`^\p{Lu}{2,}s?$`)
	reTitle   = regexp.MustCompile(`\x02[^\x03]*\x03`)
	// reAbbreviation is a period that ends no sentence.
	reAbbreviation = regexp.MustCompile(
		`(?:^|[^\p{L}])(?:Mrs?|Ms|Dr|Prof|St|vs|e\.g|i\.e|cf|\p{Lu})\.$`)
	reContraction = regexp.MustCompile(`'(?:t|re|ve|ll|d|m)$`)
	reLineMarker  = regexp.MustCompile(`^[^\p{L}\p{N}]*(?:\d+[.)][^\p{L}\p{N}]*)?$`)
)

// functionWords open a sentence or stand in a title in capitals and are never
// a name, nor the first or last word of one.
var functionWords = wordSet(`a about after again all also although always an and another any
	are as at be because been before being both but by can could did do does during each either
	else even every few finally first for from had has have he her here his how however i if in
	instead into is it its just last later let many may maybe might more most much must my neither
	never next no nor not note now of off ok on once one only or other our out over own per perhaps
	please she should since so some still such than that the their them then there these they this
	those though through thus to too under unless until up upon use used very was we were what when
	where whether which while who whose why will with within without would yes yet you your`)

// shoutedWords are words that technical text sets in capitals for stress.
var shoutedWords = wordSet(`a all always and any do does don for if important in is it never no
	not note of ok on only optional or recommended required shall should the this to todo tldr
	warning will you your must may yes`)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// takeIdentifiers records file paths, dotted names, names with an underscore
// and names with a digit.
func (d *document) takeIdentifiers() {
	text := string(d.rest)
	for _, m := range reToken.FindAllStringIndex(text, -1) {
		start := m[0]
		if text[start] == '/' && start > 0 && text[start-1] == '<' {
			continue // a closing HTML tag
		}
		name, ok := identifier(text[start:m[1]])
		if !ok {
			continue
		}
		d.add(key{groupIdent, name}, Name, name, lineOf(d.prose, start))
		d.take(start, start+len(name))
	}
}

// identifier returns the identifier that a token is or starts with.
func identifier(token string) (string, bool) {
	if !strings.Contains(token, "/") {
		if short := rePlainTail.ReplaceAllString(token, ""); isIdentifier(short) {
			return short, true
		}
	}
	return token, isIdentifier(token)
}

func isIdentifier(token string) bool {
	if !strings.ContainsFunc(token, unicode.IsLetter) || reVersion.MatchString(token) {
		return false
	}
	switch {
	case strings.Contains(strings.Trim(token, "_"), "_"):
		return true
	case unicode.IsDigit(rune(token[0])):
		return reDigitFirst.MatchString(token)
	case reMixed.MatchString(token), reDotted.MatchString(token):
		return true
	}
	// One slash between two plain words is a choice ("read/write"), so a path
	// needs a second one or a start such as "/" or "~/".
	path := strings.HasPrefix(token, "/") || strings.HasPrefix(token, "~/") ||
		strings.HasPrefix(token, ".")
	return path || strings.Count(token, "/") > 1
}

// takeAcronyms records the words in capitals. A title in capitals has none.
func (d *document) takeAcronyms() {
	text := string(d.rest)
	titles := reTitle.FindAllStringIndex(text, -1)
	for _, m := range reWord.FindAllStringIndex(text, -1) {
		word := strings.TrimSuffix(text[m[0]:m[1]], "'s")
		if !reAcronym.MatchString(word) || !standsAlone(text, m[0], m[1], "") ||
			shoutedWords[strings.ToLower(word)] {
			continue
		}
		if t := enclosing(titles, m[0]); t != nil &&
			!strings.ContainsFunc(text[t[0]:t[1]], unicode.IsLower) {
			continue
		}
		d.add(key{groupAcronym, strings.TrimSuffix(word, "s")}, Name, word, lineOf(d.prose, m[0]))
	}
}

// enclosing returns the range that holds off, or nil.
func enclosing(ranges [][]int, off int) []int {
	for _, r := range ranges {
		if r[0] <= off && off < r[1] {
			return r
		}
	}
	return nil
}

// word is one capitalized word of the prose.
type word struct {
	start, end int
	text       string
	// certain is a capital inside the word ("GitHub", "macOS"): a name even at
	// the start of a sentence.
	certain bool
}

// properNames returns the names that this document proves: runs of capitalized
// words that do not owe the capital to the start of a sentence or to a title.
func (d *document) properNames() []string {
	text := string(d.rest)
	titles := reTitle.FindAllStringIndex(text, -1)
	var names []string
	var run []word
	flush := func() {
		if name := runName(text, run); name != "" {
			names = append(names, name)
		}
		run = nil
	}
	for _, m := range reWord.FindAllStringIndex(text, -1) {
		w, ok := readWord(text, m)
		if len(run) > 0 {
			between := text[run[len(run)-1].end:m[0]]
			if !ok || (between != " " && between != "\n" && between != "-") {
				flush()
			}
		}
		if ok && enclosing(titles, m[0]) == nil {
			run = append(run, w)
		}
	}
	flush()
	return names
}

// readWord returns the word at m when it is capitalized and no acronym.
func readWord(text string, m []int) (word, bool) {
	s := strings.TrimSuffix(text[m[0]:m[1]], "'s")
	if !standsAlone(text, m[0], m[1], "") || reAcronym.MatchString(s) {
		return word{}, false
	}
	first, size := utf8.DecodeRuneInString(s)
	inner := strings.ContainsFunc(s[size:], unicode.IsUpper) && !strings.Contains(s, "'")
	capital := unicode.IsUpper(first) && strings.ContainsFunc(s, unicode.IsLower)
	w := word{start: m[0], end: m[0] + len(s), text: s, certain: inner}
	return w, capital || inner
}

// runName returns the name in a run of capitalized words. A first word that
// opens a sentence is dropped, and so are function words at both ends.
func runName(text string, run []word) string {
	if len(run) == 0 {
		return ""
	}
	if !run[0].certain && startsSentence(text, run[0].start) {
		run = run[1:]
	}
	plain := func(w word) bool {
		return functionWords[strings.ToLower(w.text)] || reContraction.MatchString(w.text)
	}
	for len(run) > 0 && plain(run[0]) {
		run = run[1:]
	}
	for len(run) > 0 && plain(run[len(run)-1]) {
		run = run[:len(run)-1]
	}
	if len(run) == 0 {
		return ""
	}
	return flatten(text[run[0].start:run[len(run)-1].end])
}

// startsSentence reports whether the word at off is the first of a sentence, a
// list item, a cell, a bracket or a quote, where any word has a capital.
func startsSentence(text string, off int) bool {
	head := text[:off]
	line := head[strings.LastIndexByte(head, '\n')+1:]
	if line != "" && len(line) <= maxMarker && reLineMarker.MatchString(line) {
		return true
	}
	trimmed := strings.TrimRight(head, " \n")
	breaks := strings.Count(head[len(trimmed):], "\n")
	if trimmed == "" || breaks > 1 {
		return true
	}
	if breaks == 1 {
		above := utf8.RuneCountInString(trimmed[strings.LastIndexByte(trimmed, '\n')+1:])
		if above < minWrapped || above > maxWrapped {
			return true
		}
	}
	last, _ := utf8.DecodeLastRuneInString(trimmed)
	if last == '.' {
		tail := trimmed[max(0, len(trimmed)-maxAbbreviation):]
		return !reAbbreviation.MatchString(tail)
	}
	return strings.ContainsRune("!?:|>…\"'([{]\x02\x03", last)
}

// countNames counts every copy of the known names, the ones at the start of a
// sentence included. The longest name wins, so "John Smith" is no copy of
// "Smith".
func (d *document) countNames(known []string) {
	byFirst := map[string][]string{}
	for _, name := range known {
		first := reWord.FindString(name)
		if !slices.Contains(byFirst[first], name) {
			byFirst[first] = append(byFirst[first], name)
		}
	}
	for _, names := range byFirst {
		slices.SortFunc(names, func(x, y string) int { return len(y) - len(x) })
	}
	text := strings.ReplaceAll(string(d.rest), "\n", " ")
	from := 0
	for _, m := range reWord.FindAllStringIndex(text, -1) {
		if m[0] < from || !standsAlone(text, m[0], m[1], "") {
			continue
		}
		for _, name := range byFirst[strings.TrimSuffix(text[m[0]:m[1]], "'s")] {
			end := m[0] + len(name)
			if strings.HasPrefix(text[m[0]:], name) && standsAlone(text, m[0], end, "") {
				d.add(key{groupName, name}, Name, name, lineOf(d.prose, m[0]))
				from = end
				break
			}
		}
	}
}
