package facts

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mad01/humanizer/internal/scrub"
)

const (
	// titleOpen and titleClose stand around the text of a heading, a table
	// header or a bold label, where a capital letter does not make a name.
	titleOpen  = '\x02'
	titleClose = '\x03'
	// taken replaces every byte of a fact that a pass has read, so no later
	// pass reads it again.
	taken = '\x1f'
	// firstHeld is the first of the private-use runes that stand for a code
	// span or a URL. The last one is the last rune there is.
	firstHeld = rune(0xF0000)
	maxHeld   = int(unicode.MaxRune - firstHeld)
)

// group tells facts apart that need their own rule for what counts as a copy.
type group string

const (
	groupNumber  group = "number" // numbers and years
	groupDate    group = "date"
	groupURL     group = "url" // URLs and email addresses
	groupCode    group = "code"
	groupQuote   group = "quote"
	groupIdent   group = "identifier"
	groupAcronym group = "acronym"
	groupName    group = "name"
)

// key identifies a fact. Two spellings of one fact have the same key.
type key struct {
	group group
	value string
}

// tally is what one document holds of one fact.
type tally struct {
	kind  Kind
	value string // the first spelling
	line  int    // the line of the first one
	count int
	forms []string // every spelling seen
}

// document is one text, read into its facts.
type document struct {
	// prose is the text without fenced code and emphasis marks. A code span or
	// a URL is one private-use rune in it. Its lines are the lines of the text.
	prose string
	// rest is prose with every fact the passes took blanked out.
	rest []byte
	// held is what the private-use runes stand for, in order.
	held []string
	// flat is prose with the held text put back and all of it on one line.
	flat string
	// unquoted is flat without the quotes, and uncoded flat without the code.
	unquoted, uncoded string
	tallies           map[key]*tally
}

// foldMarks turns the characters that a rewrite changes without changing a
// fact into one form.
var foldMarks = strings.NewReplacer(
	"\r\n", "\n",
	"\u201c", `"`, "\u201d", `"`, "\u201e", `"`,
	"\u2018", "'", "\u2019", "'",
	"\u2010", "-", "\u2011", "-", "\u2212", "-",
	"\u00b5", "\u03bc", // the micro sign and the Greek letter
)

// read finds every fact of text but the proper names, which need both texts
// (see countNames).
func read(text string) *document {
	text, _ = scrub.Clean(text, scrub.DefaultOptions())
	text = foldMarks.Replace(text)
	text = strings.Map(func(r rune) rune {
		if r >= firstHeld || r == titleOpen || r == titleClose || r == taken {
			return -1
		}
		return r
	}, text)

	d := &document{tallies: map[key]*tally{}}
	var fenced []string
	text, fenced = d.takeFencedCode(text)
	text = d.takeURLs(d.takeCodeSpans(text))
	d.prose = collapseSpaces(dropEmphasis(markTitles(text)))
	d.rest = []byte(d.prose)
	d.flat = flatten(d.expand(d.prose) + "\n" + strings.Join(fenced, "\n"))
	d.uncoded = flatten(d.prose)

	d.takeQuotes()
	d.takeEmails()
	d.takeDates()
	d.takeIdentifiers()
	d.takeNumbers()
	d.takeAcronyms()
	return d
}

// add records one copy of a fact.
func (d *document) add(k key, kind Kind, value string, line int) {
	t := d.tallies[k]
	if t == nil {
		t = &tally{}
		d.tallies[k] = t
	}
	if t.count == 0 {
		t.kind, t.value, t.line = kind, value, line
	}
	t.count++
	t.addForm(value)
}

// hint records a spelling that keeps a fact from being missing but is no fact
// of its own, such as the word "one".
func (d *document) hint(k key, value string) {
	t := d.tallies[k]
	if t == nil {
		t = &tally{}
		d.tallies[k] = t
	}
	t.addForm(value)
}

func (t *tally) addForm(value string) {
	if !slices.Contains(t.forms, value) {
		t.forms = append(t.forms, value)
	}
}

// count is the number of facts, repeats included.
func (d *document) count() int {
	n := 0
	for _, t := range d.tallies {
		n += t.count
	}
	return n
}

// copies counts how often the fact stands in the document in any of the forms,
// as a fact of its kind or as plain characters. It is never below the tally.
func (d *document) copies(k key, forms []string) int {
	count := 0
	if t := d.tallies[k]; t != nil {
		count = t.count
	}
	switch k.group {
	case groupCode:
		return count + countForms(d.uncoded, forms, "./_-", false)
	case groupQuote:
		return count + countForms(d.unquoted, forms, "", false)
	case groupURL:
		return max(count, countForms(d.flat, forms, "./_-:@#?=&%+", false))
	case groupIdent:
		return max(count, countForms(d.flat, forms, "./_-", false))
	case groupNumber, groupDate:
		return max(count, countForms(d.flat, forms, ".,:", false))
	default:
		return max(count, countForms(d.flat, forms, "", true))
	}
}

// countForms counts the copies of any form in text that stand on their own.
// A joiner between a copy and the next word makes the copy a part of something
// longer, such as "1.9" in "1.9.2".
func countForms(text string, forms []string, joiners string, foldCase bool) int {
	if len(forms) == 0 {
		return 0
	}
	quoted := make([]string, 0, len(forms))
	for _, f := range forms {
		quoted = append(quoted, regexp.QuoteMeta(f))
	}
	// The first alternative that matches wins, so the longest goes first.
	slices.SortFunc(quoted, func(x, y string) int { return len(y) - len(x) })
	pattern := strings.Join(quoted, "|")
	if foldCase {
		pattern = "(?i)" + pattern
	}
	re := regexp.MustCompile(pattern)
	n, from := 0, 0
	for from < len(text) {
		m := re.FindStringIndex(text[from:])
		if m == nil {
			break
		}
		start, end := from+m[0], from+m[1]
		if standsAlone(text, start, end, joiners) {
			n++
			from = end
			continue
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}
	return n
}

// standsAlone reports whether text[start:end] is not a part of a longer word,
// or of a longer token held together by one of the joiners.
func standsAlone(text string, start, end int, joiners string) bool {
	first, _ := utf8.DecodeRuneInString(text[start:end])
	last, _ := utf8.DecodeLastRuneInString(text[start:end])
	if isWord(first) {
		before, size := utf8.DecodeLastRuneInString(text[:start])
		beyond, _ := utf8.DecodeLastRuneInString(text[:start-size])
		if isWord(before) || (isWord(beyond) && isJoiner(before, joiners)) {
			return false
		}
	}
	if isWord(last) {
		after, size := utf8.DecodeRuneInString(text[end:])
		beyond, _ := utf8.DecodeRuneInString(text[end+size:])
		if isWord(after) || (isWord(beyond) && isJoiner(after, joiners)) {
			return false
		}
	}
	return true
}

func isJoiner(r rune, joiners string) bool {
	return r != utf8.RuneError && strings.ContainsRune(joiners, r)
}

func isWord(r rune) bool {
	return r != utf8.RuneError && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r))
}

// lineOf is the 1-based line of a byte offset in text. Every step keeps the
// line breaks, so it holds for the original too.
func lineOf(text string, off int) int { return 1 + strings.Count(text[:off], "\n") }

// take blanks a fact out of the text the later passes read. Line breaks stay.
func (d *document) take(start, end int) {
	for i := start; i < end; i++ {
		if d.rest[i] != '\n' {
			d.rest[i] = taken
		}
	}
}

// hold keeps a code span or a URL and returns the rune that stands for it,
// with the line breaks of the original behind it.
func (d *document) hold(original string) string {
	if len(d.held) >= maxHeld {
		return original
	}
	d.held = append(d.held, original)
	return string(firstHeld+rune(len(d.held)-1)) +
		strings.Repeat("\n", strings.Count(original, "\n"))
}

// expand puts the held text back in place of its runes.
func (d *document) expand(s string) string {
	var b strings.Builder
	for _, r := range s {
		if i := int(r - firstHeld); i >= 0 && i < len(d.held) {
			b.WriteString(d.held[i])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// flatten puts text on one line with single spaces.
func flatten(s string) string { return strings.Join(strings.Fields(s), " ") }

var (
	reSpaces    = regexp.MustCompile(`[ \t]+`)
	reLineEdges = regexp.MustCompile(` ?\n ?`)
)

// collapseSpaces makes every run of spaces one space and drops the ones at
// both ends of a line.
func collapseSpaces(s string) string {
	return reLineEdges.ReplaceAllString(reSpaces.ReplaceAllString(s, " "), "\n")
}

// dropEmphasis removes the "*" and "_" marks around words. A mark between two
// spaces (a list marker) or between two words (snake_case, 2*3) stays.
func dropEmphasis(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(runes); {
		mark := runes[i]
		if mark != '*' && mark != '_' {
			b.WriteRune(mark)
			i++
			continue
		}
		end := i
		for end < len(runes) && runes[end] == mark {
			end++
		}
		left, right := ' ', ' '
		if i > 0 {
			left = runes[i-1]
		}
		if end < len(runes) {
			right = runes[end]
		}
		inWord := isWord(left) && isWord(right)
		if inWord || (unicode.IsSpace(left) && unicode.IsSpace(right)) {
			b.WriteString(string(runes[i:end]))
		}
		i = end
	}
	return b.String()
}
