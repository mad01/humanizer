// Package facts compares a text before and after a rewrite and lists the hard
// facts that went missing or were added. Those are numbers, dates, URLs, code,
// quotes and names. It reads two strings and returns a result. It calls no
// model, opens no file and gives the same answer every time.
//
// A fact is a string that must survive a rewrite word for word, or in one of a
// few spellings that mean the same ("1,000" and "1000", "three" and "3", "Dec
// 28, 2026" and "2026-12-28"). The check does not read meaning: "rose 5%" and
// "fell 5%" hold the same facts.
//
// Two counts decide what is reported. The first is how often a fact stands in a
// text as a fact of its kind. The second is how often its characters stand
// there at all, such as a code span that lost its backticks. A fact is missing
// when both went down, and added when both went up. The second count keeps
// changed markup and changed word order out of the report.
package facts

import (
	"cmp"
	"slices"
)

// Kind is the type of a fact.
type Kind string

const (
	// Number is an integer, decimal, percentage, version, or a number with a
	// unit or currency. Both ends of a range are numbers of their own.
	Number Kind = "number"
	// Date is a date, a year or a clock time.
	Date Kind = "date"
	// URL is a web address.
	URL Kind = "url"
	// Email is an email address.
	Email Kind = "email"
	// Code is the content of an inline code span or a fenced code block.
	Code Kind = "code"
	// Quote is text of four words or more inside double quotes.
	Quote Kind = "quote"
	// Name is a run of capitalized words, an identifier or an acronym.
	Name Kind = "name"
)

// Change is one fact that stands a different number of times in the two texts.
type Change struct {
	Kind Kind `json:"kind"`
	// Value is the fact as the text that has more of it writes it.
	Value       string `json:"value"`
	BeforeCount int    `json:"before_count"`
	AfterCount  int    `json:"after_count"`
	// Line is the first line of the before text that holds a missing fact. An
	// added fact has none.
	Line int `json:"line,omitempty"`
}

// Summary counts the facts in each text, repeats included, and the changes.
// Zero facts before means that the check had nothing to compare.
type Summary struct {
	FactsBefore int `json:"facts_before"`
	FactsAfter  int `json:"facts_after"`
	Missing     int `json:"missing"`
	Added       int `json:"added"`
}

// Diff is the result of Compare. Neither list is ever nil.
type Diff struct {
	Missing []Change `json:"missing"`
	Added   []Change `json:"added"`
	Summary Summary  `json:"summary"`
}

// Compare lists the facts of before that after lost, in the order of before,
// and the facts that after added, in the order of after.
func Compare(before, after string) Diff {
	b, a := read(before), read(after)
	known := append(b.properNames(), a.properNames()...)
	b.countNames(known)
	a.countNames(known)

	missing, added := lost(b, a), lost(a, b)
	for i, c := range added {
		added[i].BeforeCount, added[i].AfterCount = c.AfterCount, c.BeforeCount
		added[i].Line = 0
	}
	return Diff{
		Missing: missing,
		Added:   added,
		Summary: Summary{
			FactsBefore: b.count(),
			FactsAfter:  a.count(),
			Missing:     len(missing),
			Added:       len(added),
		},
	}
}

// lost returns the facts that stand more often in from than in to, in the
// order of from.
func lost(from, to *document) []Change {
	out := []Change{}
	for k, had := range from.tallies {
		has := to.tallies[k]
		if has == nil {
			has = &tally{}
		}
		if had.count <= has.count {
			continue
		}
		forms := slices.Concat(had.forms, has.forms)
		if from.copies(k, forms) <= to.copies(k, forms) {
			continue
		}
		out = append(out, Change{
			Kind:        had.kind,
			Value:       had.value,
			BeforeCount: had.count,
			AfterCount:  has.count,
			Line:        had.line,
		})
	}
	slices.SortFunc(out, func(x, y Change) int {
		return cmp.Or(
			cmp.Compare(x.Line, y.Line),
			cmp.Compare(x.Kind, y.Kind),
			cmp.Compare(x.Value, y.Value),
		)
	})
	return out
}
