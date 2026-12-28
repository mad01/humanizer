# Rule hit rate

How often does each rule of the style pack fire on text that people wrote? A
rule that fires on much human text is too wide, whatever it catches in model
text. Run this before a new rule ships and after a change to an old one.

It needs `vale` on PATH and runs offline. Like every detection run, the
numbers belong to one Vale version, so name it when you keep a result.

## Running it

```sh
# From the repo root: the human cases of the judge eval.
go run ./evals/hitrate -files '^(hard-)?human-' evals/judge/cases

# Your own old posts: only those dated before 2022 in their frontmatter.
go run ./evals/hitrate -label "My old posts" -before 2022-01-01 <folder>

# What did one rule match? For your eyes: this prints text of the corpus.
go run ./evals/hitrate -hits Humanizer.NounStack <folder>
```

| Flag | Effect |
|---|---|
| `-label` | The name of the corpus, used as the heading of the report |
| `-files` | Only files whose name matches this regular expression |
| `-before` | Only files whose frontmatter `date` is before this day; a file without a date stops the run |
| `-hits` | Print the matches of these rules (comma-separated IDs) in place of the table |

The runner reads every `.md` and `.markdown` file in the folders you name and
the folders below them.

## Reading the table

- `files hit` and `share of files`: how many texts got at least one
  finding from the rule. This is the number to judge a rule by. One long text
  can hold many findings of the same kind.
- `findings` and `per 1000 words`: how dense the findings are. The word
  count leaves out frontmatter and fenced code, which the rules skip too.

A new rule that hits more than about one human text in five needs a tighter
pattern, or it goes. Look at its matches with `-hits` first: some of them are
real faults in the text. The older rules were never held to this line, so
SentenceLength and others sit far above it. Read those as rules to look at.

A rule that never fires proves little on a corpus this small. It shows that
the rule is not noisy, not that it works. The cases in the rule file show that.

## The corpora

Use text that people wrote by hand, such as text from before 2022. The human
cases of the judge eval are in this repo with their licenses. Every other
corpus stays outside it: commit the tables, never the text or its path.

`results/` holds the tables that settled a decision, one file per run date and
subject. Each one names its corpora.
