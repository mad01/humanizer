package main

import (
	"cmp"
	"context"
	"io"
	"time"

	"github.com/mad01/thismoon/kit/llm"
)

// evalKind is one eval this command runs: what it asks, and how an answer
// becomes a row and the rows a summary. verdictEval and clarityEval are the
// two kinds. The batch, the retries, the resume rules, the traces and the
// run directory are the same code for both.
//
// A is the answer a call returns, saved as it came back. R is the row built
// from it.
type evalKind[A any, R evalRow] struct {
	// name tells the runs of the kinds apart, in run.json and at the end of
	// a default run directory. It is "" for the verdict eval, whose run
	// directories are older than the second kind.
	name        string
	prompt      string // the system prompt every call sends
	defaultArms string // the -arms of a run that names none; "" is every arm

	// ask makes one paid call through the production path.
	ask func(context.Context, llm.Backend, string) (*A, error)
	// logLine is the answer's part of a job's progress line.
	logLine func(A) string
	row     func(job, callRecord[A]) R

	// list prints the sign-off document of -list.
	list func(io.Writer, []Case)
	// summary renders summary.md.
	summary func(io.Writer, runMeta, []Case, []R, []ErrRow)
	// oracle runs the grading without a model, for -oracle and -null.
	oracle func(w io.Writer, cases []Case, reps int, null string) error
}

// runDirName names a default run directory by when the run started.
func (k evalKind[A, R]) runDirName(started time.Time) string {
	if k.name == "" {
		return started.Format(runIDLayout)
	}
	return started.Format(runIDLayout) + "-" + k.name
}

// evalRow is a scored result of any kind.
type evalRow interface {
	// key names the job the row came from.
	key() rowKey
}

type rowKey struct {
	arm, caseID string
	rep         int
}

func compareKeys(a, b rowKey) int {
	return cmp.Or(cmp.Compare(a.arm, b.arm), cmp.Compare(a.caseID, b.caseID), a.rep-b.rep)
}
