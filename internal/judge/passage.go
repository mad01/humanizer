package judge

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// passage is a text with every run of whitespace folded into one space, so
// a quote matches across a line wrap, plus the way back to the line numbers
// of the text as it was given.
type passage struct {
	text  string
	lines []int // the 1-based line of each byte of text
}

func newPassage(raw string) passage {
	var b strings.Builder
	var lines []int
	line, gap := 1, false
	for _, r := range raw {
		if unicode.IsSpace(r) {
			if r == '\n' {
				line++
			}
			gap = b.Len() > 0
			continue
		}
		if gap {
			b.WriteByte(' ')
			lines = append(lines, line)
			gap = false
		}
		n, _ := b.WriteRune(r) // a strings.Builder never fails
		for range n {
			lines = append(lines, line)
		}
	}
	return passage{text: b.String(), lines: lines}
}

// normalizeSpace folds whitespace the way newPassage does.
func normalizeSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// find returns the offset of every place quote is in the passage, in order.
// Places where the quote stands as whole words win: "the art" is not in
// "the article" when "the art" is there too. With none, the places inside a
// longer word count, since the quote is still a substring.
func (p passage) find(quote string) []int {
	quote = normalizeSpace(quote)
	if quote == "" {
		return nil
	}
	var all, whole []int
	for from := 0; ; {
		i := strings.Index(p.text[from:], quote)
		if i < 0 {
			break
		}
		at := from + i
		all = append(all, at)
		if p.wholeWords(at, at+len(quote)) {
			whole = append(whole, at)
		}
		from = at + 1
	}
	if len(whole) > 0 {
		return whole
	}
	return all
}

// wholeWords reports whether text[start:end] cuts no word at either end.
func (p passage) wholeWords(start, end int) bool {
	before, _ := utf8.DecodeLastRuneInString(p.text[:start])
	first, _ := utf8.DecodeRuneInString(p.text[start:])
	last, _ := utf8.DecodeLastRuneInString(p.text[:end])
	after, _ := utf8.DecodeRuneInString(p.text[end:])
	cutsFirst := isWordRune(before) && isWordRune(first)
	cutsLast := isWordRune(last) && isWordRune(after)
	return !cutsFirst && !cutsLast
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
