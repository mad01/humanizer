# Clarity eval

A measurement of `humanizer judge --clarity`, the mode that reports unclear
spots with a plainer wording for each. It answers two questions. Does the mode
find the spots that are really there? And how often does it report something
in text that is fine?

The judge eval one folder up does the running: same cases, same runner, same
run directory, same way to resume. Its [README](../README.md) covers those.
This folder holds what is different, the label file and this page.

## Measured

Claude Haiku 5.5, 33 cases, 5 reps, 2026-12-28. The first column is the prompt
before tuning on the same cases
([summary](../results/2026-12-28-clarity-baseline-33-cases.md)), the second is
the prompt now ([summary](../results/2026-12-28-clarity-tuned.md)).

| | before | now |
|---|---|---|
| recall, all spots | 17% (18 of 105) | 48% (50 of 105) |
| recall, figures of speech | 33% (18 of 55) | 44% (24 of 55) |
| recall, name changes | 0% (0 of 50) | 52% (26 of 50) |
| recall, train split | 30% (15 of 50) | 62% (31 of 50) |
| recall, test split | 5% (3 of 55) | 35% (19 of 55) |
| findings per 1000 human words | 1.5 | 3.2 |
| findings dropped | 2% | 1% |
| errors | 0 | 0 |
| output tokens per call | 519 | 999 |
| median latency | 2.7 s | 5.1 s |
| cost per call | $0.00046 | $0.00074 |

What the numbers say:

- The mode finds about half of the spots. A result without findings does not
  prove a passage clear.
- Recall on the test split is lower than on the train split, before and after.
  Most of its figures are single words that pass for plain ones: "common
  culprits", "more machinery", "the two worst offenders". The mode still finds
  almost none of those.
- Name changes score the same on both splits, 13 of 25. The mode misses a
  second name in a list of definitions. In `ai-library-concepts` it often finds
  the change but quotes a later place than the label, which counts as a miss.
- The findings on human text are above 3.0 per 1000 words, the limit set
  before the tuning. Of the 61 findings, 43 are figures of speech and 18 are
  name changes. The figures are real ones, such as "every feature under the
  sun". Some of the name changes are only descriptions of the thing.

An earlier run on the first 27 cases, with the prompt before tuning, is in
[2026-12-28-clarity.md](../results/2026-12-28-clarity.md).

The tuning took three rounds on the train split. Round 1 made the model list
the names of each thing before the findings, and it brought most of the gain on
name changes. Round 2 said that a description or a variant of one word is no
second name. Round 3 asked for a written verdict on each pair of names. Recall
and noise stayed about the same, and 4 of its 95 replies came back empty, so it
was dropped.

## Running it

```
cd humanizer                                   # the repo root
go run ./evals/judge -clarity -list            # the labels and the human cases, no network
go run ./evals/judge -clarity -oracle          # grading check, must score 100% recall
go run ./evals/judge -clarity -dry             # calls, tokens and cost, no network
source ~/.secrets.sh                           # exports OPENROUTER_API_KEY
go run ./evals/judge -clarity -reps 1 -filter terse   # a small paid run
go run ./evals/judge -clarity                  # the full run, 5 reps
```

There is one arm by default, `haiku55`: the model the judge uses when nothing
overrides it. `-arms` picks others from the same list as the judge eval.
A run goes to `evals/judge/runs/<timestamp>-clarity/`. When a run settles a
decision, copy its `summary.md` to `evals/judge/results/` as
`<date>-clarity.md`.

The full run of 2026-12-28 cost $0.123. `-dry` said $0.142: it counts the
output of a verdict, which is a little longer.

## Cases and labels

Every passage is a case of the judge eval, and none is written by hand. Six
`ai-*` cases were added for this eval, because the first set had only two name
changes: `ai-design-overview`, `ai-support-reply`, `ai-help-article`,
`ai-architecture-scheduler`, `ai-library-concepts` and `ai-security-advisory`.
They were made the way the others were. Eight ordinary writing prompts went to
three models, no prompt asked for a name change, and the texts with a sure one
were kept, one per prompt. They run in the verdict eval too, so a verdict run
from now on has six more AI cases than the recorded ones.

- The positive set is the `ai-*` cases with at least one label in
  `labels.json`. They measure recall.
- The false-alarm set is every case labeled `likely_human`. Few or no
  findings is the right answer there.

The other cases do not run, since they have no right answer here.

A label is the exact words from the passage, their kind, and the literal
wording that makes them a finding. For a `name_change` the literal wording is
the first name. The runner refuses a label whose quote is not in the passage
exactly once.

Label only a spot you are sure of. It is sure when all three hold:

1. The words are not meant literally, or they are a second name for one thing.
2. They are not a term of art. "Warmed the cache" and "in-flight request" are
   terms, so they have no label.
3. A literal phrase of about the same length says the same.

Two `ai-*` cases hold clear figures of speech and still have no label:
`ai-debugging-story` is a story, and `ai-devblog-week-learned` is a personal
blog entry. The prompt says that such text keeps its figures, so a label there
would count a right answer as a miss. `hard-slop-anchor` is a written fixture,
so it stays out too.

The set is small: 21 spots in 14 cases, 11 figures of speech and 10 name
changes. One spot is worth five points of recall, and ten points within its
kind. More real text with sure spots would help more than more reps. Do not
write examples to fill the set.

A label edit needs no new call. The runner grades the saved answers again.

## Reading the summary

- **Recall**: the share of labeled spots that a finding overlaps, over all
  reps. The finding's kind does not have to match.
- **False alarms per 1000 words**: findings on the human cases. Read the table
  of those findings before you call them wrong. People write figures of speech
  too, and seven of the human cases are blog posts.
- **Dropped**: the share of findings the judge threw away because their quote
  is not in the passage. A high share means the model does not copy exactly.
- **Latency, tokens and cost**: as in the judge eval, plus the cost per call.

A finding on a labeled case that overlaps no label counts neither way. It may
be right: only the sure spots have a label.

Recall alone is easy to raise, because a prompt that reports more finds more.
Judge a prompt change on recall and false alarms together. Tune on
`-split train` and read `-split test` once at the end. Never copy a passage or
a label into the prompt; a test checks that.
