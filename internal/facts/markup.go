package facts

import (
	"regexp"
	"strings"
	"unicode"
)

// minQuoteWords is the length from which text in double quotes is a quotation.
// Shorter text is a term or a scare quote.
const minQuoteWords = 4

var (
	reFence = regexp.MustCompile("^([ \t>]*(?:(?:[-*+]|\\d+[.)])[ \t]+)?)(`{3,}|~{3,})(.*)$")
	reTicks = regexp.MustCompile("`+")
	reURL   = regexp.MustCompile(`(?i)\b(?:(?:https?|ftp)://|www\.)[^\s<>"|` + "`" + `]+`)
	reEmail = regexp.MustCompile(
		`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)*\.\p{L}{2,}`)

	reHeading   = regexp.MustCompile(`^([ \t>]*#{1,6}[ \t]+)(.+)$`)
	reUnderline = regexp.MustCompile(`^(?:=+|-+)[ \t]*$`)
	reTableRule = regexp.MustCompile(`^[ \t>]*\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t:-]*)+$`)
	// reLabel is bold text that opens a line, a list item or a table cell.
	reLabel = regexp.MustCompile(
		`^([^\p{L}\p{N}*_]*(?:\d+[.)][^\p{L}\p{N}*_]*)?(?:[-*+][ \t][^\p{L}\p{N}*_]*)?)` +
			`(\*\*[^*]+\*\*|__[^_]+__)`)
)

// takeFencedCode records the fenced code blocks and returns the text with
// their lines blank, and the blocks. A block without an end runs to the end of
// the text, as in CommonMark.
func (d *document) takeFencedCode(text string) (rest string, blocks []string) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		m := reFence.FindStringSubmatch(lines[i])
		if m == nil || (m[2][0] == '`' && strings.Contains(m[3], "`")) {
			continue
		}
		open := i
		var body []string
		lines[i] = ""
		for i++; i < len(lines); i++ {
			line := lines[i]
			lines[i] = ""
			if closesFence(line, m[2]) {
				break
			}
			body = append(body, dropIndent(line, len(m[1])))
		}
		block := strings.TrimRight(strings.Join(body, "\n"), "\n")
		if strings.TrimSpace(block) == "" {
			continue
		}
		d.add(key{groupCode, block}, Code, block, open+1)
		blocks = append(blocks, block)
	}
	return strings.Join(lines, "\n"), blocks
}

func closesFence(line, fence string) bool {
	line = strings.Trim(line, " \t>")
	return len(line) >= len(fence) && strings.Trim(line, fence[:1]) == ""
}

// dropIndent removes the indent of the opening fence from a line of its block,
// so a block that moves out of a list stays the same.
func dropIndent(line string, indent int) string {
	for indent > 0 && line != "" && strings.ContainsRune(" \t>", rune(line[0])) {
		line = line[1:]
		indent--
	}
	return line
}

// takeCodeSpans records the inline code and puts a held rune in its place.
func (d *document) takeCodeSpans(text string) string {
	var b strings.Builder
	from := 0
	for from < len(text) {
		open := reTicks.FindStringIndex(text[from:])
		if open == nil {
			break
		}
		start, inner := from+open[0], from+open[1]
		size := closingTicks(text[inner:], inner-start)
		if size < 0 {
			b.WriteString(text[from:inner])
			from = inner
			continue
		}
		b.WriteString(text[from:start])
		raw := text[inner : inner+size]
		if code := flatten(raw); code != "" {
			d.add(key{groupCode, code}, Code, code, lineOf(text, start))
		}
		b.WriteString(d.hold(raw))
		from = inner + size + (inner - start)
	}
	b.WriteString(text[from:])
	return b.String()
}

// closingTicks returns the offset of the next run of exactly n backticks in
// the same paragraph, or -1.
func closingTicks(text string, n int) int {
	for from := 0; ; {
		m := reTicks.FindStringIndex(text[from:])
		if m == nil || strings.Contains(text[from:from+m[0]], "\n\n") {
			return -1
		}
		if m[1]-m[0] == n {
			return from + m[0]
		}
		from += m[1]
	}
}

// takeURLs records the web addresses and puts a held rune in their place.
func (d *document) takeURLs(text string) string {
	var b strings.Builder
	from := 0
	for _, m := range reURL.FindAllStringIndex(text, -1) {
		url := trimURL(text[m[0]:m[1]])
		d.add(key{groupURL, url}, URL, url, lineOf(text, m[0]))
		b.WriteString(text[from:m[0]])
		b.WriteString(d.hold(url))
		from = m[0] + len(url)
	}
	b.WriteString(text[from:])
	return b.String()
}

// trimURL drops what belongs to the sentence or the markup around a URL: final
// punctuation, emphasis marks, and a closing bracket the URL did not open.
func trimURL(url string) string {
	for {
		short := strings.TrimRight(url, ".,;:!?'*_")
		for _, pair := range []string{"()", "[]", "{}"} {
			if strings.HasSuffix(short, pair[1:]) &&
				strings.Count(short, pair[1:]) > strings.Count(short, pair[:1]) {
				short = short[:len(short)-1]
			}
		}
		if short == url {
			return url
		}
		url = short
	}
}

// markTitles puts the title marks around the text of headings, table headers
// and bold labels.
func markTitles(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		next := ""
		if i+1 < len(lines) {
			next = lines[i+1]
		}
		switch {
		case strings.TrimSpace(line) == "":
		case reHeading.MatchString(line):
			m := reHeading.FindStringSubmatch(line)
			lines[i] = m[1] + asTitle(m[2])
		case reUnderline.MatchString(next) && !reUnderline.MatchString(line),
			strings.Contains(line, "|") && reTableRule.MatchString(next):
			lines[i] = asTitle(line)
		default:
			if m := reLabel.FindStringSubmatchIndex(line); m != nil {
				lines[i] = line[:m[4]] + asTitle(line[m[4]:m[5]]) + line[m[5]:]
			}
		}
	}
	return strings.Join(lines, "\n")
}

func asTitle(s string) string { return string(titleOpen) + s + string(titleClose) }

// takeQuotes records the quotations. The words inside stay for the later
// passes, so a number survives when its quote becomes reported speech.
func (d *document) takeQuotes() {
	var unquoted strings.Builder
	from := 0
	for open := 0; open < len(d.prose); open++ {
		if d.prose[open] != '"' || !opensQuote(d.prose, open) {
			continue
		}
		size := strings.IndexByte(d.prose[open+1:], '"')
		if size < 0 {
			break
		}
		end := open + 1 + size
		inner := d.prose[open+1 : end]
		if strings.Contains(inner, "\n\n") || strings.TrimRight(inner, " \n") != inner {
			continue
		}
		// The final comma or period belongs to the sentence around the quote.
		quote := strings.TrimRight(flatten(d.expand(inner)), ",.")
		if len(strings.Fields(quote)) >= minQuoteWords {
			d.add(key{groupQuote, quote}, Quote, quote, lineOf(d.prose, open))
			unquoted.WriteString(d.prose[from:open])
			unquoted.WriteByte(taken)
			from = end + 1
		}
		open = end
	}
	unquoted.WriteString(d.prose[from:])
	d.unquoted = flatten(d.expand(unquoted.String()))
}

// opensQuote reports whether the quote mark at off can open a quotation: text
// follows it, and no word ends in front of it (as in 5").
func opensQuote(text string, off int) bool {
	if off+1 >= len(text) || text[off+1] == ' ' || text[off+1] == '\n' {
		return false
	}
	if off == 0 {
		return true
	}
	before := []rune(text[max(0, off-4):off])
	last := before[len(before)-1]
	return !isWord(last) && !strings.ContainsRune(".,!?;", last) && !unicode.Is(unicode.Co, last)
}

// takeEmails records the email addresses.
func (d *document) takeEmails() {
	for _, m := range reEmail.FindAllIndex(d.rest, -1) {
		email := string(d.rest[m[0]:m[1]])
		d.add(key{groupURL, email}, Email, email, lineOf(d.prose, m[0]))
		d.take(m[0], m[1])
	}
}
