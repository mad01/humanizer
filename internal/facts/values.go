package facts

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const months = `(Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|June?|July?|` +
	`Aug(?:ust)?|Sept?(?:ember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)\b\.?`

// monthNumbers has the first three letters of each month.
var monthNumbers = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// Each date pattern names its parts, so one reader serves them all. The most
// complete form goes first.
var datePatterns = []*regexp.Regexp{
	regexp.MustCompile(`\b(?P<year>\d{4})-(?P<month>\d{2})-(?P<day>\d{2})(?:T|\b)`),
	regexp.MustCompile(
		`\b(?P<day>\d{1,2})(?:st|nd|rd|th)?(?:\sof)?[\s-](?P<name>` + months +
			`)(?:(?:,?\s|-)(?P<year>\d{4})\b)?`),
	regexp.MustCompile(
		`\b(?P<name>` + months + `)\s(?P<day>\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s(?P<year>\d{4})\b)?`),
	regexp.MustCompile(`\b(?P<name>` + months + `),?\s(?P<year>\d{4})\b`),
}

var (
	reSlashDate = regexp.MustCompile(`\b\d{1,2}/\d{1,2}/(?:\d{4}|\d{2})\b`)
	reClock     = regexp.MustCompile(
		`(\d{1,2})(?::(\d{2})(?::(\d{2}))?)?(?:\s?([AaPp])(?:[Mm]\b|\.[Mm]\.))?`)

	reNumber = regexp.MustCompile(
		`([$€£¥] ?)?(\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)*)`)
	// reUnit is what follows a number: letters right behind it, or one word
	// after a space or a hyphen.
	reUnit = regexp.MustCompile(`^([ \n-]?)([\p{L}%°]+(?:/\p{L}+)?)`)
	// reRange is what stands between the two numbers of a range.
	reRange = regexp.MustCompile(`^(?: ?[-–] ?|\s(?:to|and|or)\s)$`)
	// reMarker is the start of a line up to the number of a list item or a
	// heading, and reMarkerEnd what follows that number.
	reMarker    = regexp.MustCompile(`^[ >#\x02]*$`)
	reMarkerEnd = regexp.MustCompile(`^[.)][ \n]`)
	reWordRun   = regexp.MustCompile(`\p{L}+`)
	// reYear is a bare number that reads as a year, or as a decade.
	reYear = regexp.MustCompile(`^(?:19|20)\d\ds?$`)
)

// units maps the spellings of a unit to one of them. A letter alone after a
// space ("5 x 3") is a unit only when it is not in attachedOnly.
var units = unitTable(map[string]string{
	"%":   "percent",
	"ns":  "nanosecond",
	"μs":  "microsecond us",
	"ms":  "millisecond msec",
	"s":   "second sec",
	"min": "minute",
	"h":   "hour hr",
	"day": "", "week": "", "month": "", "year": "yr",
	"B":  "byte",
	"kB": "KB kilobyte", "MB": "megabyte", "GB": "gigabyte", "TB": "terabyte",
	"KiB": "", "MiB": "", "GiB": "",
	"m": "meter metre", "km": "kilometer kilometre", "kg": "kilogram",
	"$": "dollar USD", "€": "euro EUR",
	"hundred": "", "k": "K thousand", "M": "million", "G": "billion bn",
	"x": "times ×",
})

// scales are the units that only write a whole number shorter: "5k" is 5000.
var scales = map[string]string{
	"hundred": "00", "k": "000", "M": "000000", "G": "000000000",
}

var attachedOnly = map[string]bool{"x": true, "k": true, "K": true, "G": true}

// unitTable turns the canonical unit and its other spellings into a lookup,
// and adds the plural of every spelled-out unit.
func unitTable(spellings map[string]string) map[string]string {
	const spelledOut = 3 // letters from which a unit is a word, not a symbol
	table := map[string]string{}
	for unit, others := range spellings {
		for _, s := range append(strings.Fields(others), unit) {
			table[s] = unit
			if len(s) >= spelledOut {
				table[s+"s"] = unit
			}
		}
	}
	return table
}

// numberWords are the words that stand for a number. A word is a fact when it
// counts something. "one" and the ordinals often do not ("one of the reasons",
// "the first thing"), so those only keep the digits from being missing.
var numberWords = map[string]struct {
	digits, unit string
	hintOnly     bool
}{
	"two": {digits: "2"}, "three": {digits: "3"}, "four": {digits: "4"},
	"five": {digits: "5"}, "six": {digits: "6"}, "seven": {digits: "7"},
	"eight": {digits: "8"}, "nine": {digits: "9"}, "ten": {digits: "10"},
	"eleven": {digits: "11"}, "twelve": {digits: "12"},

	"zero":    {digits: "0", hintOnly: true},
	"one":     {digits: "1", hintOnly: true},
	"both":    {digits: "2", hintOnly: true},
	"twice":   {digits: "2", unit: "x", hintOnly: true},
	"first":   {digits: "1", unit: "st", hintOnly: true},
	"second":  {digits: "2", unit: "nd", hintOnly: true},
	"third":   {digits: "3", unit: "rd", hintOnly: true},
	"fourth":  {digits: "4", unit: "th", hintOnly: true},
	"fifth":   {digits: "5", unit: "th", hintOnly: true},
	"sixth":   {digits: "6", unit: "th", hintOnly: true},
	"seventh": {digits: "7", unit: "th", hintOnly: true},
	"eighth":  {digits: "8", unit: "th", hintOnly: true},
	"ninth":   {digits: "9", unit: "th", hintOnly: true},
	"tenth":   {digits: "10", unit: "th", hintOnly: true},
}

// takeDates records the dates and the clock times.
func (d *document) takeDates() {
	for _, re := range datePatterns {
		for _, m := range re.FindAllSubmatchIndex(d.rest, -1) {
			d.takeDate(re, m)
		}
	}
	for _, m := range reSlashDate.FindAllIndex(d.rest, -1) {
		date := string(d.rest[m[0]:m[1]])
		d.add(key{groupDate, date}, Date, date, lineOf(d.prose, m[0]))
		d.take(m[0], m[1])
	}
	for _, m := range reClock.FindAllSubmatchIndex(d.rest, -1) {
		d.takeClock(m)
	}
}

// takeDate records one match of a date pattern. A full date hints at its
// shorter forms, so "Dec 28" is not missing from a text with "2026-12-28".
func (d *document) takeDate(re *regexp.Regexp, m []int) {
	part := func(name string) string {
		i := re.SubexpIndex(name)
		if i < 0 || m[2*i] < 0 {
			return ""
		}
		return string(d.rest[m[2*i]:m[2*i+1]])
	}
	year, day := part("year"), part("day")
	month, _ := strconv.Atoi(part("month"))
	if name := part("name"); name != "" {
		month = monthNumbers[strings.ToLower(name[:3])]
	}
	dayOfMonth, _ := strconv.Atoi(day)
	if month < 1 || month > 12 || dayOfMonth > 31 {
		return
	}
	value := flatten(strings.TrimSuffix(string(d.rest[m[0]:m[1]]), "T"))
	value = strings.TrimSuffix(value, ".")
	date := func(y string, dom int) key {
		return key{groupDate, fmt.Sprintf("%s-%02d-%02d", y, month, dom)}
	}
	if year != "" && day != "" {
		d.hint(date("", dayOfMonth), value)
		d.hint(date(year, 0), value)
	}
	d.add(date(year, dayOfMonth), Date, value, lineOf(d.prose, m[0]))
	d.take(m[0], m[1])
}

// takeClock records one clock time: minutes, "am" or "pm" make it one.
func (d *document) takeClock(m []int) {
	part := func(i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return string(d.rest[m[2*i]:m[2*i+1]])
	}
	minutes, half := part(2), strings.ToLower(part(4))
	if minutes == "" && half == "" {
		return
	}
	hour, _ := strconv.Atoi(part(1))
	minute, _ := strconv.Atoi(minutes)
	if hour > 24 || minute > 59 || (half != "" && (hour < 1 || hour > 12)) ||
		!standsAlone(string(d.rest), m[0], m[1], ".:") {
		return
	}
	if half != "" {
		hour %= 12
		if half == "p" {
			hour += 12
		}
	}
	value := flatten(string(d.rest[m[0]:m[1]]))
	at := key{groupDate, strings.TrimSuffix(fmt.Sprintf("%d:%02d:%s", hour, minute, part(3)), ":")}
	d.add(at, Date, value, lineOf(d.prose, m[0]))
	d.take(m[0], m[1])
}

// number is one number in the prose, with the unit or currency it carries.
type number struct {
	start, end int
	digits     string
	sign       string
	unit       string
	currency   string
	marker     bool // the number of a list item or a heading
}

// takeNumbers records the numbers, in digits and in words.
func (d *document) takeNumbers() {
	text := string(d.rest)
	var found []number
	for _, m := range reNumber.FindAllStringSubmatchIndex(text, -1) {
		if n, ok := readNumber(text, m); ok {
			found = append(found, n)
		}
	}
	shareUnits(text, found)
	for _, n := range found {
		value := flatten(text[n.start:n.end])
		k := key{groupNumber, n.sign + n.digits + n.currency + n.unit}
		if n.marker {
			d.hint(k, value)
			continue
		}
		kind := Number
		if reYear.MatchString(value) {
			kind = Date
		}
		d.add(k, kind, value, lineOf(d.prose, n.start))
		d.take(n.start, n.end)
	}
	d.takeNumberWords()
}

// readNumber reads the sign, the "v" of a version and the unit around the
// digits of one match. It refuses digits that are a part of a word.
func readNumber(text string, m []int) (number, bool) {
	n := number{
		start:  m[0],
		end:    m[1],
		digits: strings.ReplaceAll(text[m[4]:m[5]], ",", ""),
	}
	if m[2] >= 0 {
		n.currency = strings.TrimSpace(text[m[2]:m[3]])
	}
	before, size := utf8.DecodeLastRuneInString(text[:n.start])
	beyond, _ := utf8.DecodeLastRuneInString(text[:n.start-size])
	switch {
	case (before == 'v' || before == 'V') && !isWord(beyond):
		n.start -= size
	case before == '-' && (beyond == utf8.RuneError || strings.ContainsRune(" \n(|~", beyond)):
		n.sign = "-"
		n.start -= size
	case isWord(before):
		return n, false
	}

	lineStart := strings.LastIndexByte(text[:n.start], '\n') + 1
	n.marker = len(n.digits) <= 3 && reMarker.MatchString(text[lineStart:n.start]) &&
		reMarkerEnd.MatchString(text[n.end:])
	n.unit, size = readUnit(text[n.end:])
	n.end += size
	n.digits, n.unit = writeOut(n.digits, n.unit)
	return n, true
}

// writeOut turns a scale behind a whole number into its zeros.
func writeOut(digits, unit string) (string, string) {
	if zeros, ok := scales[unit]; ok && !strings.Contains(digits, ".") {
		return digits + zeros, ""
	}
	return digits, unit
}

// readUnit returns the unit at the start of text and its length in bytes.
func readUnit(text string) (unit string, size int) {
	m := reUnit.FindStringSubmatch(text)
	if m == nil {
		return "", 0
	}
	known, ok := units[m[2]]
	switch {
	case m[1] == "" && ok:
		return known, len(m[0])
	case m[1] == "":
		return m[2], len(m[0]) // "3rd", "5px": the letters are the unit
	case ok && !attachedOnly[m[2]]:
		return known, len(m[0])
	default:
		return "", 0
	}
}

// shareUnits gives both ends of a range the unit that only one of them has:
// "10 to 20 ms" and "$10-20".
func shareUnits(text string, found []number) {
	for i := range max(len(found)-1, 0) {
		low, high := &found[i], &found[i+1]
		if !reRange.MatchString(text[low.end:high.start]) {
			continue
		}
		if low.unit == "" && low.currency == "" &&
			!reYear.MatchString(text[low.start:low.end]) {
			low.unit = high.unit
		}
		if high.currency == "" && high.unit == "" {
			high.currency = low.currency
		}
	}
}

// takeNumberWords records "two" to "twelve" and hints at the other words. The
// last part of a compound ("twenty-two") is no number of its own.
func (d *document) takeNumberWords() {
	text := string(d.rest)
	for _, m := range reWordRun.FindAllStringIndex(text, -1) {
		word, ok := numberWords[strings.ToLower(text[m[0]:m[1]])]
		if !ok || !standsAlone(text, m[0], m[1], "") ||
			(m[0] > 1 && text[m[0]-1] == '-' && isWord(rune(text[m[0]-2]))) {
			continue
		}
		unit, end := word.unit, m[1]
		if unit == "" {
			var size int
			unit, size = readUnit(text[m[1]:])
			end += size
		}
		digits, unit := writeOut(word.digits, unit)
		k, value := key{groupNumber, digits + unit}, flatten(text[m[0]:end])
		if word.hintOnly {
			d.hint(k, value)
			continue
		}
		d.add(k, Number, value, lineOf(d.prose, m[0]))
		d.take(m[0], end)
	}
}
