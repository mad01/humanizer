package voice

import (
	"regexp"
	"strings"
)

// Layout counts the markdown structure that ComputeMarkdown leaves out of
// the prose. Headings are ATX ("## Heading") and setext (underlined with "="
// or "-") headings of level 2 and deeper, since a level 1 heading is the
// title. A list item counts once, however many lines its text wraps over.
// Rates are per 1000 prose words.
type Layout struct {
	HeadingCount          int     `json:"heading_count"`
	HeadingsPer1000Words  float64 `json:"headings_per_1000_words"`
	QuestionHeadingCount  int     `json:"question_heading_count"`
	ListLineCount         int     `json:"list_line_count"`
	ListLinesPer1000Words float64 `json:"list_lines_per_1000_words"`
	TableRowCount         int     `json:"table_row_count"`
}

// The inline markup countReadWords looks through.
const (
	inlineCode = "`[^`\n]+`"
	// linkText captures the text in the brackets of a link, which can hold
	// brackets one level deep.
	linkText = `\[((?:[^\[\]]|\[[^\[\]]*\])*)\]`
	// linkTarget is the "(url)" or "[reference]" after the text. A URL can
	// hold parentheses one level deep.
	linkTarget = `(?:\((?:[^()]|\([^()]*\))*\)|\[[^\[\]]*\])`
	htmlTag    = `</?[a-zA-Z][a-zA-Z0-9-]*(?:\s(?:"[^"]*"|'[^']*'|[^<>"'])*)?/?>`
)

var (
	reClosingHashes = regexp.MustCompile(`(?:^|[ \t]+)#+[ \t]*$`)
	reInlineCode    = regexp.MustCompile(inlineCode)
	reLink          = regexp.MustCompile(linkText + linkTarget)
	reInlineMarkup  = regexp.MustCompile(
		inlineCode + `|!?` + linkText + linkTarget + `|` + htmlTag)
	reURL = regexp.MustCompile(`(?i)\b(?:[a-z][a-z0-9+.-]*://|www\.)[^\s<>|]+`)
	// reUnderscoreBold skips underscores inside a word: a__b__c is not bold.
	reUnderscoreBold = regexp.MustCompile(`\b_{2,3}[^\s_](?:[^\n]*?[^\s_])?_{2,3}\b`)
)

// ComputeMarkdown profiles the prose of a markdown document and fills
// Profile.Layout. Frontmatter, fenced code, headings, lists, table rows,
// images, blockquotes, lines of HTML and link definitions are left out before
// the metrics run, so the word count and every rate cover the prose alone.
func ComputeMarkdown(text string) Profile {
	return readMarkdown(text).profile()
}

// ReadWords counts the words a reader of a markdown document reads: the
// prose, headings, lists, table cells and blockquotes, without frontmatter
// and fenced code.
func ReadWords(text string) int {
	return readMarkdown(text).readWords
}

// markdownDoc is a markdown document split into its prose and its layout.
type markdownDoc struct {
	prose    string
	layout   Layout
	sections []section
	// boldCount counts bold spans outside code, in the prose and in the
	// layout lines.
	boldCount int
	// readWords counts the words a reader reads: the prose, headings, lists,
	// table cells and blockquotes.
	readWords int
}

// section is a heading of any level and the prose below it, up to the next
// heading.
type section struct {
	level   int
	heading string
	prose   string
	// endsInProse reports whether the last block is a prose paragraph, not a
	// list, table, image, blockquote or code block.
	endsInProse bool
}

// profile computes the voice profile of the prose, with the layout counts.
func (d markdownDoc) profile() Profile {
	p := Compute(d.prose)
	layout := d.layout
	layout.HeadingsPer1000Words = per1000(layout.HeadingCount, p.WordCount)
	layout.ListLinesPer1000Words = per1000(layout.ListLineCount, p.WordCount)
	p.Layout = &layout
	return p
}

// readMarkdown splits a markdown document. Frontmatter and fenced code are
// left out, so a "# " line inside a code block is not a heading. Each layout
// line is counted and blanked, which keeps it a paragraph break in the prose.
func readMarkdown(text string) markdownDoc {
	lines, fenced := markdownLines(text)
	var r docReader
	for i, kind := range classifyLines(lines, fenced) {
		r.addLine(strings.TrimLeft(lines[i], " \t"), kind)
	}
	r.endSection()
	r.doc.prose = strings.Join(r.prose, "\n")
	r.doc.readWords = countReadWords(strings.Join(r.read, "\n"))
	return r.doc
}

// docReader builds a markdownDoc line by line.
type docReader struct {
	doc markdownDoc
	// prose is the document without its code, and with its layout blanked.
	prose []string
	// read is every line that shows its reader words.
	read []string
	// setext is the text of a setext heading, up to its underline.
	setext []string
	// sectionStart is where the prose of the open section starts, and
	// endsInProse is what its last block so far says.
	sectionStart int
	endsInProse  bool
}

// addLine takes the next line, trimmed of leading space.
func (r *docReader) addLine(line string, kind lineKind) {
	if kind == lineCode {
		r.endsInProse = false
		return
	}
	r.doc.boldCount += countBold(line)
	r.addReadLine(line, kind)
	switch kind {
	case lineProse:
		r.prose = append(r.prose, line)
		r.endsInProse = true
		return
	case lineWordless:
		r.prose = append(r.prose, line)
		return
	}
	r.prose = append(r.prose, "")
	switch kind {
	case lineHeading:
		r.startSection(parseHeading(line))
	case lineSetext:
		r.setext = append(r.setext, strings.TrimSpace(line))
	case lineUnderline:
		level := 2
		if line[0] == '=' {
			level = 1
		}
		r.startSection(section{level: level, heading: strings.Join(r.setext, " ")})
		r.setext = nil
	case lineListItem:
		r.doc.layout.ListLineCount++
		r.endsInProse = false
	case lineTable:
		r.doc.layout.TableRowCount++
		r.endsInProse = false
	case lineListText, lineImage, lineQuote:
		r.endsInProse = false
	}
}

// addReadLine keeps what countReadWords counts. A list marker is not a word,
// and a link definition does not show.
func (r *docReader) addReadLine(line string, kind lineKind) {
	switch kind {
	case lineDefinition:
		return
	case lineListItem:
		line = reListItem.ReplaceAllString(line, "")
	}
	r.read = append(r.read, line)
}

// startSection ends the open section and opens s below the last line read.
func (r *docReader) startSection(s section) {
	r.endSection()
	r.sectionStart, r.endsInProse = len(r.prose), false
	r.doc.sections = append(r.doc.sections, s)
	r.doc.layout.addHeading(s)
}

func (r *docReader) endSection() {
	if n := len(r.doc.sections); n > 0 {
		r.doc.sections[n-1].prose = strings.Join(r.prose[r.sectionStart:], "\n")
		r.doc.sections[n-1].endsInProse = r.endsInProse
	}
}

// countReadWords counts the words that show when text is rendered. A URL is
// one word.
func countReadWords(text string) int {
	return len(tokenizeWords(reURL.ReplaceAllString(visibleText(text), "url")))
}

// visibleText drops images, HTML tags and the targets of links from text.
// Inline code stays as it is.
func visibleText(text string) string {
	return reInlineMarkup.ReplaceAllStringFunc(text, func(s string) string {
		switch s[0] {
		case '`':
			return s
		case '[':
			return visibleText(reLink.FindStringSubmatch(s)[1])
		default:
			return " "
		}
	})
}

// parseHeading reads an ATX heading, a line that reATXHeading matches. The
// section has no prose yet.
func parseHeading(line string) section {
	m := reATXHeading.FindStringSubmatch(line)
	heading := strings.TrimSpace(reClosingHashes.ReplaceAllString(m[2], ""))
	return section{level: len(m[1]), heading: heading}
}

// isTitle reports whether the heading is of level 1, which the heading counts
// leave out.
func (s section) isTitle() bool { return s.level == 1 }

func (s section) isQuestion() bool {
	return strings.HasSuffix(strings.TrimRight(s.heading, " \t#"), "?")
}

func (l *Layout) addHeading(s section) {
	if s.isTitle() {
		return
	}
	l.HeadingCount++
	if s.isQuestion() {
		l.QuestionHeadingCount++
	}
}

// countBold counts the **bold** and __bold__ spans of a line outside fenced
// code. An inline code span is one plain character here, so the ** inside it
// is not bold and a bold code span still is.
func countBold(line string) int {
	line = reInlineCode.ReplaceAllString(line, "x")
	return len(reBold.FindAllString(line, -1)) + len(reUnderscoreBold.FindAllString(line, -1))
}

// stripFrontmatter drops a YAML frontmatter block at the very top: a first
// line of "---" through the next "---" line. Without that closing line the
// text comes back unchanged.
func stripFrontmatter(text string) string {
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return text
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[i+1:], "\n")
		}
	}
	return text
}

func per1000(count, words int) float64 {
	if words == 0 {
		return 0
	}
	return float64(count) * 1000.0 / float64(words)
}
