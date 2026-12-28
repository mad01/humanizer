package main

import (
	"context"

	"github.com/mad01/thismoon/kit/progstatus"
)

// runBatch and rerender run the shared runner on the verdict eval, which is
// what the tests of the batch use.

func runBatch(
	ctx context.Context,
	o runOptions,
	cases []Case,
	status *progstatus.Reporter,
) error {
	return runKindBatch(ctx, verdictEval(), o, cases, status)
}

func rerender(dir string, cases []Case) error { return rerenderKind(verdictEval(), dir, cases) }
