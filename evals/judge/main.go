// Command judge runs the humanizer judge eval: every labeled case under
// cases/ through the production judge path on each configured arm, with
// repetitions, and writes results, errors, traces, and a markdown summary.
// With -clarity it runs the eval of the judge's clarity mode instead
// (clarity/README.md), through the same runner.
//
//	source ~/.secrets.sh                      # OPENROUTER_API_KEY
//	go run ./evals/judge -list                # the sign-off document, no network
//	go run ./evals/judge -oracle              # grading sanity check, no network
//	go run ./evals/judge -null likely_ai      # grading sanity check, no network
//	go run ./evals/judge -arms haiku55 -reps 1 -filter slop   # smoke test
//	go run ./evals/judge -dry                 # calls, tokens and cost of a run, no network
//	go run ./evals/judge                      # the full matrix
//	go run ./evals/judge -clarity             # the clarity eval on its one arm
//	go run ./evals/judge -out evals/judge/runs/<ts>   # resume a run: ask the jobs left, retry the errors
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mad01/thismoon/kit/evalbatch"
	"github.com/mad01/thismoon/kit/llm"
	"github.com/mad01/thismoon/kit/progstatus"
)

// runIDLayout names a run by when its first invocation started.
const runIDLayout = "20060102-150405"

func main() {
	var (
		casesDir = flag.String("cases", "evals/judge/cases", "directory of case files")
		clarity  = flag.Bool("clarity", false, "run the eval of the clarity mode instead of the verdict")
		labels   = flag.String(
			"labels",
			"evals/judge/clarity/labels.json",
			"label file of the clarity eval",
		)
		armIDs = flag.String(
			"arms",
			"",
			"comma-separated arm ids (default: all; with -clarity: "+clarityArm+")",
		)
		reps   = flag.Int("reps", 5, "repetitions per case and arm")
		outDir = flag.String(
			"out",
			"",
			"run directory (default: evals/judge/runs/<timestamp>); an existing one resumes",
		)
		workers = flag.Int(
			"workers",
			4,
			fmt.Sprintf("concurrent requests, 1 to %d", maxWorkers),
		)
		maxRounds = flag.Int(
			"max-rounds",
			evalbatch.DefaultMaxRounds,
			"rounds a job that ends in an error gets; a rerun into the same -out starts the next",
		)
		filter = flag.String("filter", "", "only cases whose id contains this substring")
		split  = flag.String("split", "all", "only cases in this split: train, test, or all")
		list   = flag.Bool("list", false, "print the sign-off document and exit")
		oracle = flag.Bool(
			"oracle",
			false,
			"grade the labels themselves (must score 100%) and exit",
		)
		null = flag.String(
			"null",
			"",
			"grade this constant verdict (must score poorly) and exit",
		)
		dry = flag.Bool(
			"dry",
			false,
			"print the calls, the estimated tokens and the estimated cost of the run and exit",
		)
		report = flag.String("report", "", "re-render summary.md for this run directory and exit")
	)
	flag.Parse()
	status := progstatus.New("humanizer")
	err := run(runOptions{
		casesDir: *casesDir, clarity: *clarity, labelsPath: *labels, armIDs: *armIDs, reps: *reps,
		outDir: *outDir, workers: *workers, maxRounds: *maxRounds, filter: *filter, split: *split,
		list: *list, oracle: *oracle, null: *null, dry: *dry, report: *report,
	}, status)
	if err != nil {
		// An interrupted run already reported idle (runKindBatch).
		if !errors.Is(err, errInterrupted) {
			status.Error(err.Error())
		}
		fmt.Fprintln(os.Stderr, "judge eval:", err)
		os.Exit(1)
	}
}

type runOptions struct {
	casesDir   string
	clarity    bool
	labelsPath string // of the clarity eval
	armIDs     string
	reps       int
	outDir     string
	workers    int
	maxRounds  int
	filter     string
	split      string
	list       bool
	oracle     bool
	null       string
	dry        bool
	report     string

	// selectBackend builds a backend from kit/llm options; nil is
	// llm.Select. Tests put a fake here, so no test calls a provider.
	selectBackend func(llm.Options) (llm.Backend, error)
}

// run does the eval; status reports the paid phase to the terminal, so an
// unfocused tab shows when the matrix finishes, fails, or was interrupted.
func run(o runOptions, status *progstatus.Reporter) error {
	cases, err := loadCases(o.casesDir)
	if err != nil {
		return err
	}
	if !o.clarity {
		return runKind(verdictEval(), o, cases, status)
	}
	labels, err := loadLabels(o.labelsPath, cases)
	if err != nil {
		return err
	}
	return runKind(clarityEval(labels), o, clarityCases(cases, labels), status)
}

// runKind does what the flags ask of one kind of eval.
func runKind[A any, R evalRow](
	kind evalKind[A, R],
	o runOptions,
	cases []Case,
	status *progstatus.Reporter,
) error {
	if o.list {
		kind.list(os.Stdout, cases)
		return nil
	}
	if o.report != "" {
		return rerenderKind(kind, o.report, cases)
	}
	cases = filterCases(cases, o.filter, o.split)
	if len(cases) == 0 {
		return errors.New("no cases match the filter and split")
	}
	if o.oracle || o.null != "" {
		return kind.oracle(os.Stdout, cases, o.reps, o.null)
	}
	if o.dry {
		return printDry(os.Stdout, kind.prompt, kind.defaultArms, o, cases)
	}
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
		syscall.SIGHUP,
	)
	defer stop()
	return runKindBatch(ctx, kind, o, cases, status)
}

// errInterrupted marks a run a signal stopped before every job finished.
var errInterrupted = errors.New("interrupted")

// runKindBatch asks every (arm, case, rep) job of the selection and writes the
// run directory. The jobs are a kit/evalbatch batch (jobs.go), so a rerun
// into the same -out asks only the jobs that have not finished, and gives
// each job that ended in an error row a new round, up to -max-rounds. One
// process at a time works in a run directory: open locks it until the
// batch closes. The files are written from what the batch collected, at
// the end and on a stop, so a resume never loses a row.
func runKindBatch[A any, R evalRow](
	ctx context.Context,
	kind evalKind[A, R],
	o runOptions,
	cases []Case,
	status *progstatus.Reporter,
) (err error) {
	b, err := newBatch(kind, o, cases)
	if err != nil {
		return err
	}
	bt, err := b.open(o.workers, o.maxRounds)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, bt.Close()) }()
	meta := newRunMeta(bt.Started(), kind.prompt, b.arms, cases, o.reps)
	meta.Eval = kind.name
	if bt.Resumed() {
		meta.Resumed = &b.started
	}
	fmt.Fprintln(os.Stderr, b.startLine(bt, len(cases), o.reps))
	status.Working(
		fmt.Sprintf("judging %d cases on %d arms, %d reps", len(cases), len(b.arms), o.reps),
	)
	driveErr := bt.Drive(ctx)
	res, err := b.collect(bt)
	if err != nil {
		return errors.Join(driveErr, err)
	}
	meta.Finished = time.Now()
	summary, err := writeRun(b, meta, cases, res)
	if err != nil {
		return err
	}
	fmt.Print(summary)
	fmt.Fprintf(os.Stderr, "\nrun written to %s\n", b.dir)
	if driveErr != nil {
		return driveErr
	}
	if res.pending > 0 {
		status.Idle()
		return fmt.Errorf(
			"%w with %d of %d jobs done; the same command with -out %s resumes it "+
				"and retries each job that ended in an error, up to %d rounds (-max-rounds)",
			errInterrupted, len(b.jobs)-res.pending, len(b.jobs), b.dir, o.maxRounds,
		)
	}
	status.Done(fmt.Sprintf("%d answers, %d errors", len(res.rows), len(res.errs)))
	return nil
}

// newBatch checks the flags a batch reads and builds the batch of the
// selection: its arms, backend, run directory and every (arm, case, rep)
// job. It makes the run directory and its traces/.
func newBatch[A any, R evalRow](
	kind evalKind[A, R],
	o runOptions,
	cases []Case,
) (*batch[A, R], error) {
	arms, err := selectArms(cmp.Or(o.armIDs, kind.defaultArms))
	if err != nil {
		return nil, err
	}
	if err := checkBatchFlags(o); err != nil {
		return nil, err
	}
	selectBackend := o.selectBackend
	if selectBackend == nil {
		selectBackend = llm.Select
	}
	backend, err := probeBackend(selectBackend)
	if err != nil {
		return nil, err
	}
	b := &batch[A, R]{
		kind: kind, backend: backend, dir: o.outDir, arms: arms, selectBackend: selectBackend,
		started: time.Now(), jobs: buildJobs(cases, arms, o.reps),
	}
	if b.dir == "" {
		b.dir = filepath.Join("evals/judge/runs", kind.runDirName(b.started))
	}
	b.traceDir = filepath.Join(b.dir, "traces")
	if err := os.MkdirAll(b.traceDir, 0o755); err != nil {
		return nil, err
	}
	return b, nil
}

// checkBatchFlags checks the numeric flags a batch reads.
func checkBatchFlags(o runOptions) error {
	if o.reps < 1 {
		return errors.New("-reps must be at least 1")
	}
	if o.workers < 1 || o.workers > maxWorkers {
		return fmt.Errorf("-workers is %d, it must be 1 to %d", o.workers, maxWorkers)
	}
	if o.maxRounds < 1 {
		return errors.New("-max-rounds must be at least 1")
	}
	return nil
}

// probeBackend returns the name of the backend the jobs go through, so a
// missing key fails the run before any job instead of once per job.
func probeBackend(selectBackend func(llm.Options) (llm.Backend, error)) (string, error) {
	be, err := selectBackend(llm.Options{Backend: judgeBackend})
	if err != nil {
		return "", fmt.Errorf("%w (source ~/.secrets.sh)", err)
	}
	return be.Name(), nil
}

// startLine says what this invocation of the batch bt does, and in which
// run directory: -out is relative to the working directory.
func (b *batch[A, R]) startLine(bt *evalbatch.Batch, cases, reps int) string {
	if bt.Resumed() {
		return fmt.Sprintf("resuming %s: %s", absPath(b.dir), bt.Counts())
	}
	return fmt.Sprintf("judging %d cases on %d arms, %d reps: %d jobs into %s",
		cases, len(b.arms), reps, len(b.jobs), absPath(b.dir))
}

// absPath is dir as an absolute path for the start line, or dir itself
// when the working directory cannot be read.
func absPath(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// writeRun writes the run directory's rows, error rows, run.json and
// summary.md, and returns the summary.
func writeRun[A any, R evalRow](
	b *batch[A, R],
	meta runMeta,
	cases []Case,
	res batchResults[R],
) (string, error) {
	dir := b.dir
	if err := writeJSONL(filepath.Join(dir, "results.jsonl"), res.rows); err != nil {
		return "", err
	}
	if err := writeJSONL(filepath.Join(dir, "errors.jsonl"), res.errs); err != nil {
		return "", err
	}
	if err := writeJSON(filepath.Join(dir, "run.json"), meta); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	b.kind.summary(&buf, meta, cases, res.rows, res.errs)
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// rerenderKind rebuilds summary.md for an existing run from its results and
// errors files, so a report change applies to past runs too. Cases without
// rows (filtered out at run time) are dropped from the grid.
func rerenderKind[A any, R evalRow](kind evalKind[A, R], dir string, cases []Case) error {
	var meta runMeta
	if data, err := os.ReadFile(filepath.Join(dir, "run.json")); err == nil {
		_ = json.Unmarshal(data, &meta)
	}
	if meta.Eval != kind.name {
		return fmt.Errorf("%s is a run of the other eval; -clarity picks the clarity one", dir)
	}
	rows, err := readJSONL[R](filepath.Join(dir, "results.jsonl"))
	if err != nil {
		return err
	}
	errs, err := readJSONL[ErrRow](filepath.Join(dir, "errors.jsonl"))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.key().caseID] = true
	}
	var ran []Case
	for _, c := range cases {
		if seen[c.ID] {
			ran = append(ran, c)
		}
	}
	if len(meta.Arms) == 0 {
		meta.Arms = allArms()
	}
	var buf bytes.Buffer
	kind.summary(&buf, meta, ran, rows, errs)
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Print(buf.String())
	return nil
}

func readJSONL[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []T
	dec := json.NewDecoder(f)
	for dec.More() {
		var it T
		if err := dec.Decode(&it); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, it)
	}
	return out, nil
}

func filterCases(cases []Case, substr, split string) []Case {
	var out []Case
	for _, c := range cases {
		if substr != "" && !strings.Contains(c.ID, substr) {
			continue
		}
		if split != "all" && c.Split != split {
			continue
		}
		out = append(out, c)
	}
	return out
}

// buildJobs lists every (arm, case, rep) job, rep by rep, so a stopped run
// has asked each case on each arm before it repeats any.
func buildJobs(cases []Case, arms []Arm, reps int) []job {
	var jobs []job
	for rep := range reps {
		for _, arm := range arms {
			for _, c := range cases {
				jobs = append(jobs, job{c: c, arm: arm, rep: rep})
			}
		}
	}
	return jobs
}

// printSynthetic runs the grading path without a model: the oracle feeds
// each label back as the verdict and must score 100%; a constant verdict
// must score the base rate. Either failing means the harness is broken.
func printSynthetic(w io.Writer, cases []Case, reps int, constant string) error {
	arm := Arm{ID: "oracle", Model: "none", Notes: "labels fed back as verdicts"}
	if constant != "" {
		arm = Arm{ID: "null-" + constant, Model: "none", Notes: "constant verdict " + constant}
	}
	var rows []Row
	for rep := range reps {
		for _, c := range cases {
			verdict := c.Label
			if constant != "" {
				verdict = constant
			}
			if verdict == "unknown" {
				verdict = "mixed"
			}
			rows = append(rows, Row{
				ID: c.ID, Bucket: c.Bucket, Label: c.Label, Variant: arm.ID, Rep: rep,
				Verdict: verdict, Confidence: 0.5, Grade: grade(c, verdict), Model: arm.Model,
			})
		}
	}
	writeSummary(w, "synthetic", []Arm{arm}, cases, rows, nil, reps)
	return nil
}

// runMeta is run.json: what the run asked for.
type runMeta struct {
	RunID string `json:"run_id"`
	Eval  string `json:"eval,omitempty"` // evalKind.name
	// StartedAt is when the first invocation on the run directory started,
	// and Resumed, set on a resume, when the latest one did.
	StartedAt          time.Time  `json:"started_at"`
	Resumed            *time.Time `json:"resumed,omitempty"`
	Finished           time.Time  `json:"finished"`
	Arms               []Arm      `json:"arms"`
	Reps               int        `json:"reps"`
	Cases              []string   `json:"cases"`
	SystemPromptSHA    string     `json:"system_prompt_sha256"`
	SystemPrompt       string     `json:"system_prompt"`
	JudgeContractRetry bool       `json:"judge_contract_retry"`
}

// newRunMeta is run.json for a run whose first invocation started at
// started; the run id is that time.
func newRunMeta(started time.Time, prompt string, arms []Arm, cases []Case, reps int) runMeta {
	sum := sha256.Sum256([]byte(prompt))
	m := runMeta{
		RunID: started.Format(runIDLayout), StartedAt: started, Arms: arms, Reps: reps,
		SystemPromptSHA: hex.EncodeToString(sum[:]), SystemPrompt: prompt,
		JudgeContractRetry: true,
	}
	for _, c := range cases {
		m.Cases = append(m.Cases, c.ID)
	}
	return m
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func writeJSONL[T any](path string, items []T) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	enc := json.NewEncoder(f)
	for _, it := range items {
		if err := enc.Encode(it); err != nil {
			return err
		}
	}
	return f.Close()
}
