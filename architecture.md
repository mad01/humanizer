# humanizer architecture

## Overview

humanizer is a tool: one Go program installed to `~/code/bin/humanizer` that
detects AI-writing patterns in text and computes quantitative voice
profiles. At runtime it is a short-lived CLI (`detect`, `profile`, `rules`)
or an MCP stdio server (`humanizer mcp`) launched by an MCP host. For span
detection the tool shells out to a `vale` subprocess against an embedded
style pack rather than matching patterns itself. Everything runs offline;
the statistical detector and voice profiler are pure Go with no subprocess
at all.

## Structure

```
cmd/humanizer/       entrypoint; delegates to internal/cli
internal/cli/        cobra command tree: root, detect, judge, scan, profile,
                     rules, narrative, lint, fix, rewrite, facts, mcp, docs,
                     doctor, version
internal/selfcheck/  the `humanizer doctor` checks, read-only
internal/goscan/     Go source prose extraction: goscan.go (walk plus the
                     file filters), extract.go (one go/ast visitor per
                     extraction site), document.go (a file's blocks joined
                     into one document plus the line map back to source)
internal/rules/      vale integration: embed.go (pack embedding + cache
                     extraction), vale.go (subprocess run + JSON parsing),
                     metadata.go (rule metadata from YAML headers),
                     profile.go (the profile table and its limits),
                     vale/styles/Humanizer/*.yml (62 rules),
                     vale/styles/STE/*.yml (6 rules; internal/glossary
                     generates a seventh, STE.Glossary)
internal/narrative/  StoryScope narrative rubric: 30 discourse-level fiction
                     features plus a rendered LLM judge prompt — static data,
                     no detection engine
internal/judge/      LLM judge: judge.go (Select, Run, the verdict prompt),
                     clarity.go (RunClarity, the clarity prompt),
                     passage.go (a quote back to its line)
internal/voice/      profile.go (Compute), markdown.go (ComputeMarkdown,
                     Layout), mdlines.go (classifyLines),
                     statistical.go (DetectStatistical),
                     wholetext.go (CheckText, the whole-text checks of a
                     profile), diff.go (DiffProfiles)
internal/scrub/      Layer A watermark scrub: carrier tables, Inspect (lint),
                     Clean (fix) — deterministic, offline
internal/rewrite/    Layer B watermark rewrite: prompt.go (BuildPrompt),
                     select.go (candidate scoring), backend.go (hardened
                     ollama/openai HTTP), rewrite.go (orchestration)
internal/facts/      fact check of a rewrite: Compare takes the text before
                     and after and lists the facts lost and added. Pure
internal/mcpserver/  server.go plus one tools_*.go file per tool group
testdata/            ai_sample.md / human_sample.md fixtures
evals/judge/         eval of the judge's verdicts on labeled passages
evals/hitrate/       how often each span rule fires on human text
```

`internal/rules`, `internal/voice`, `internal/scrub`, `internal/rewrite`, and
`internal/facts` hold all the logic; `internal/cli` and `internal/mcpserver` are thin frontends
over the same functions, so CLI and MCP results never diverge.

The watermark half (`internal/scrub`, `internal/rewrite`) is a Go port of
watermarks-remover's text scripts (MIT, ported at `28eca2d`). `scrub`
classifies each rune against fixed carrier tables — one classifier drives both
`Inspect` (the lint report) and `Clean` (the fix), so they never disagree — and
is fully deterministic and offline. `rewrite` targets statistical marks the
scrub can't reach: its default backend only builds the prompt (offline), while
the `ollama`/`openai-compatible` backends make network calls and are therefore
CLI-only under the MCP sandbox.

## Data flow

Span detection (`detect` / `humanizer_detect`): the text lands in
`rules.Detect`. It calls `EnsurePack` to extract the embedded style pack
to the cache directory if needed, without the rules' test cases, writes the
text to a temp file, and runs
`vale --output=JSON --no-global --config=<config>` via `runVale`. The config
is `<cache>/.vale.ini`. A run with a text-type profile (`message`, `blog`,
`doc`, `pr`) uses `<cache>/.vale.<name>.ini` instead, which
`ensureTextConfig` writes: the same config plus the profile's length caps. A
run with a Simplified Technical English profile uses a config of its own under
`<cache>/ste/`.
`parseValeJSON` turns vale alerts into findings; `parseValeWarnings` turns
what vale printed on stderr into notes (stderr in the CLI, and `notes` in
`--json` and over MCP); `filterAndEnrich` applies the `--min-severity` and
`--rule` filters and attaches rule metadata.
`humanizer_detect_file` takes the same path through `rules.DetectFile` but
hands vale the on-disk file, so vale sees the real extension. The configs
cover `.md`, `.markdown` and `.txt`; `DetectFile` adds a note for any other
file, since vale reports nothing on it.

Statistical detection (`detect --statistical` /
`humanizer_detect_statistical`): `voice.DetectStatistical` runs whole-sample
checks (sentence-length uniformity, contraction rate, em-dash density,
heading density, anaphora), each gated on a minimum sample size. No vale, no
spans: findings describe the sample as a whole. Both front ends enter through
`voice.CheckText`. With a text-type profile it also reads the text as markdown
and checks it against the profile's limits on the whole text. Two examples are
the mean sentence length of a blog post and the word budget of a message.
Those limits sit beside the length caps in the profile table
(`internal/rules`), so `internal/voice` holds the checks and no limit. In the
CLI, `voice.Narrow` applies `--rule` and `--min-severity` to the findings.

Source prose (`scan --go`): `goscan.Scan` walks the path and parses each Go
file with `go/parser`, comments kept. One visitor per extraction site turns
doc comments, cobra fields, MCP `Description` strings, the message arguments
of the error constructors, and `jsonschema` tags into blocks carrying their
file and line. With `--detect`, `goscan.Render` joins a file's blocks into
one document so `rules.Detect` runs once per file, and `Doc.SourceLine` maps
each finding's line back to the Go source it came from.

Profiling: `voice.Compute` tokenizes the text and produces the metric set
(counts, sentence-length distribution, punctuation densities, contraction
rate, Flesch reading ease, top n-grams); `voice.DiffProfiles` computes the
metric-by-metric delta for `profile --diff` and `humanizer_voice_diff`.
`voice.ComputeMarkdown` (`--markdown`, the tools' `markdown` input) gives
each line a kind (`classifyLines`), leaves frontmatter, fenced code and layout
lines out of the prose and fills `Profile.Layout` with heading, list-item and
table-row counts. The counts
are for comparing a draft's layout to a reference text; nothing scores them.

Fact check (`facts` / `humanizer_fact_diff`): `facts.Compare` reads both texts
into numbers, dates, addresses, code, quotes and names, and compares them as
multisets. It runs the Layer A scrub over both sides first, so `fix` never
changes a fact. A capitalized word is a name when either text proves it away
from the start of a sentence, so the names are counted after both texts are
read. `rewrite.Rewrite` runs the same function on the output of a model
backend, and `SelectCandidate` uses the number of lost facts as its first key.

Rule metadata: `metadata.go` parses the `# humanizer-*` comment headers of
every embedded YAML once and serves them to `rules list` / `rules explain`
and the matching MCP tools.

Narrative rubric (`narrative` / `humanizer_narrative_rubric`): the
`narrative` package holds the 30 StoryScope core features as static data and
renders them into a judge prompt. Nothing here scores text — the features
need a reader's judgment, so the surfaces only serve the rubric and the
calling agent runs the LLM pass.

Judge (`judge` / `humanizer_judge`, `judge --clarity` /
`humanizer_clarity`): one model call over the whole text, asked once more when
the reply breaks the JSON contract. Each mode has its own prompt and result
type. The clarity mode asks for the unclear spots with exact quotes.
`passage.go` then finds each quote in the text, sets its line, and drops a
finding whose quote is not there.

## Storage

The embedded style pack extracts to `~/.cache/humanizer/vale` on first use
(`EnsurePack`); override the location with `HUMANIZER_CACHE_DIR` or
`XDG_CACHE_HOME`. That cache is the only thing humanizer writes. Everything
else it reads (input files, temp files for vale) is transient.

## Interfaces

CLI: `detect [file]` (flags `--min-severity`, `--rule`, `--profile`,
`--statistical`, `--max-words`, `--json`), `scan [path]` (`--go`, `--detect`, `--holistic`, `--kind`; it
takes a path rather than stdin, defaulting to the current directory),
`judge [file]` (`--clarity`, `--backend`, `--model`, `--json`),
`profile [file]` (`--diff`, `--markdown`, `--json`), `rules list`
(`--category`, `--json`), `rules explain <rule_id>`, `rules profiles`, and
`narrative` (`--prompt`, `--json`). The CLI also has `lint`, `fix`, `rewrite`,
`facts <before-file> <after-file>` (`--json`), `doctor` (read-only checks of
vale, the style pack cache and the judge backend), `docs`, `mcp`, and `version [-o json]` (the bare version token, or the four-key
build metadata object shared across the repo's components). All text commands
read stdin when the file argument is omitted or `-`.

MCP: `humanizer mcp` starts a stdio server (MCP Go SDK) exposing sixteen
tools: `humanizer_status`, `humanizer_detect`, `humanizer_detect_file`,
`humanizer_scan_go`, `humanizer_detect_statistical`, `humanizer_rules_list`,
`humanizer_rules_explain`, `humanizer_narrative_rubric`, `humanizer_judge`, `humanizer_clarity`,
`humanizer_voice_profile`, `humanizer_voice_diff`, `humanizer_lint`,
`humanizer_fix`, `humanizer_rewrite`, `humanizer_fact_diff`. Handlers call the same internal
functions as the CLI. When the consuming repo registers the server it
runs under an srt sandbox (`~/.config/srt/humanizer.json`, launched through
`srt-run`): no network, and `humanizer_detect_file`/`humanizer_scan_go`
read only prose and Go files under the settings' `allowRead` roots. The
sandbox settings are the consuming repo's wiring
([thismoon ADR-0006](https://github.com/mad01/thismoon/blob/main/docs/adr/0006-recipe-layering-and-platform-deps.md)),
not this code.

Runtime dependency: `vale` must be on `$PATH` for span detection;
`humanizer doctor` and `humanizer_status` report whether it is installed. The statistical, voice,
and rules-metadata paths work without it.
