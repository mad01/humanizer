package voice

import (
	"regexp"
	"strings"
)

// lineKind is what one line of a markdown document is to its reader.
type lineKind int

const (
	// lineBlank is an empty line, or one with nothing but an HTML comment.
	lineBlank lineKind = iota
	// lineProse is a line of a paragraph.
	lineProse
	// lineWordless is a thematic break, such as "---" after a blank line, or
	// another line without a word. It is part of no block.
	lineWordless
	// lineMarkup is a line of HTML tags, or a <summary> label.
	lineMarkup
	// lineDefinition is the target of a reference link: "[1]: https://...".
	lineDefinition
	// lineHeading is an ATX heading: "## Heading".
	lineHeading
	// lineSetext is the text of a setext heading, and lineUnderline the line
	// of "=" or "-" below it.
	lineSetext
	lineUnderline
	// lineListItem is the marker line of a list item, and lineListText a line
	// that continues one.
	lineListItem
	lineListText
	lineTable
	lineImage
	lineQuote
	// lineCode is a line of a fenced code block, the fences included.
	lineCode
)

var (
	reATXHeading      = regexp.MustCompile(`^(#{1,6})(?:[ \t]+(.*))?$`)
	reSetextUnderline = regexp.MustCompile(`^(?:=+|-+)[ \t]*$`)
	reThematicBreak   = regexp.MustCompile(
		`^(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	// reListItem captures the number of an ordered item.
	reListItem = regexp.MustCompile(`^(?:[-*+]|(\d+)[.)])[ \t]`)
	// reLinkDefinition leaves out a footnote ("[^1]: text"), which is text.
	reLinkDefinition = regexp.MustCompile(
		`^\[[^\]^][^\]]*\]:[ \t]*\S+(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*$`)
	reSummary = regexp.MustCompile(`(?i)<summary\b[^>]*>.*?</summary>`)
	reImgTag  = regexp.MustCompile(`(?i)<img\b`)
	// reComment also matches inline code, so a comment shown there stays.
	reComment = regexp.MustCompile("(?s)`[^`\n]+`|<!--.*?-->")
)

// markdownLines splits a markdown document into lines and tells which of them
// are fenced code. Frontmatter is dropped. An HTML comment is blanked and
// keeps its line breaks.
func markdownLines(text string) (lines []string, fenced []bool) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines = strings.Split(stripFrontmatter(text), "\n")
	fenced = fencedLines(lines)
	open := make([]string, len(lines)) // the lines without the fenced ones
	for i, line := range lines {
		if !fenced[i] {
			open[i] = line
		}
	}
	kept := reComment.ReplaceAllStringFunc(strings.Join(open, "\n"), func(s string) string {
		if s[0] == '`' {
			return s
		}
		return strings.Repeat("\n", strings.Count(s, "\n"))
	})
	for i, line := range strings.Split(kept, "\n") {
		if !fenced[i] {
			lines[i] = line
		}
	}
	return lines, fenced
}

// classifyLines returns the kind of each line.
func classifyLines(lines []string, fenced []bool) []lineKind {
	kinds := make([]lineKind, len(lines))
	var c lineClassifier
	for i, line := range lines {
		kinds[i] = c.next(line, fenced[i])
		if kinds[i] != lineUnderline {
			continue
		}
		// The underline makes the whole paragraph above it the heading.
		for j := i - 1; j >= 0 && kinds[j] == lineProse; j-- {
			kinds[j] = lineSetext
		}
	}
	return kinds
}

// lineClassifier holds what decides the kind of a line besides its own text.
// The zero value is the start of a document.
type lineClassifier struct {
	// above is the kind of the line above.
	above lineKind
	// inList reports whether a list item is open, so that an indented line
	// belongs to it.
	inList bool
}

// next classifies one line and moves on to the line below it.
func (c *lineClassifier) next(line string, fenced bool) lineKind {
	indented := strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")
	kind := lineCode
	if !fenced {
		kind = c.kindOf(line, indented)
	}
	switch {
	case kind == lineListItem:
		c.inList = true
	case kind == lineBlank, kind == lineListText, indented:
		// An open item stays open.
	case kind == lineCode && c.above == lineCode:
		// Only the opening fence tells whether the code is in the item.
	default:
		c.inList = false
	}
	c.above = kind
	return kind
}

// kindOf classifies a line outside fenced code.
func (c *lineClassifier) kindOf(line string, indented bool) lineKind {
	trimmed := strings.TrimLeft(line, " \t")
	inParagraph := c.above == lineProse
	switch {
	case trimmed == "":
		return lineBlank
	case inParagraph && reSetextUnderline.MatchString(trimmed):
		return lineUnderline
	case reThematicBreak.MatchString(trimmed):
		return lineWordless
	case reATXHeading.MatchString(trimmed):
		return lineHeading
	case isListItem(trimmed, inParagraph):
		return lineListItem
	case strings.HasPrefix(trimmed, "|"):
		return lineTable
	case strings.HasPrefix(trimmed, "!["):
		return lineImage
	case strings.HasPrefix(trimmed, ">"):
		return lineQuote
	case reLinkDefinition.MatchString(trimmed):
		return lineDefinition
	case len(tokenizeWords(trimmed)) == 0:
		return lineWordless
	case isMarkup(trimmed):
		if strings.Contains(trimmed, "![") || reImgTag.MatchString(trimmed) {
			return lineImage
		}
		return lineMarkup
	case c.inList && (indented || c.above == lineListItem || c.above == lineListText):
		return lineListText
	case c.above == lineQuote, c.above == lineTable:
		// Without a blank line between them, the line is part of that block.
		return c.above
	default:
		return lineProse
	}
}

// isListItem reports whether a trimmed line starts a list item. As in
// CommonMark, a number other than 1 starts none inside a paragraph, where it
// is the wrapped text of a sentence.
func isListItem(trimmed string, inParagraph bool) bool {
	m := reListItem.FindStringSubmatch(trimmed)
	return m != nil && (!inParagraph || m[1] == "" || m[1] == "1")
}

// isMarkup reports whether a line shows its reader no sentence: HTML tags, a
// <summary> label or a linked image.
func isMarkup(line string) bool {
	return len(tokenizeWords(visibleText(reSummary.ReplaceAllString(line, "")))) == 0
}
