# humanizer

![humanizer: finds the patterns that make prose read as AI-written. A hand-drawn style robot in a false nose and moustache marks a line on a page.](docs/banner.png)

`humanizer` shells out to [vale](https://vale.sh) against a bundled Humanizer style pack to flag AI-writing patterns in text. It also computes quantitative voice profiles (sentence length distribution, punctuation densities, contraction rate, Flesch reading ease) and can diff two samples metric by metric. In markdown mode the profile also counts a post's layout (headings, list lines, table rows), so a draft's layout can be compared to a reference text of your choosing. Both the CLI and the MCP server are in this binary.

It also lints and fixes the invisible watermark carriers that get embedded in text: zero-width and format Unicode, bidi overrides, tag characters, variation selectors, and exotic space homoglyphs. `lint` reports them, `fix` scrubs them, and `rewrite` builds a prompt for the statistical (token-sampling) marks a scrub can't reach. This half is ported from [watermarks-remover](https://github.com/guillaumemeyer/watermarks-remover) (MIT, ported at `28eca2d`).

## How it works

Detection is purely deterministic. The tool flags patterns; rewriting is left to the calling agent. Two independent paths cover different tells:

- Vale span rules: the embedded style pack matches specific phrasing and reports a line/column span.
- Statistical detector: whole-sample checks (sentence-length uniformity, contraction rate, semicolon absence, heading density, anaphora) catch structural tells that no single sentence exhibits. Two more (short-text em-dash, long-text em-dash density) apply a house style rule. Each is gated on a minimum sample size.

Run both for full coverage.

The watermark side (`lint`, `fix`, `rewrite`) is separate from the AI-writing detection above. `lint` and `fix` are deterministic and offline: they classify each code point against fixed tables and strip or normalize the carriers, preserving load-bearing invisibles. `rewrite` handles statistical marks a scrub can't reach. By default it only builds the prompt, so it too is offline; the model backends are opt-in and CLI-only.

### Style pack

The Humanizer style pack ships embedded in the binary under `internal/rules/vale/styles/Humanizer/`. It contains 62 rules. Most come from Wikipedia's "Signs of AI writing" and the fiction-prose tells surfaced by StoryScope ([arXiv:2604.03136](https://arxiv.org/abs/2604.03136)). The `clarity` category covers long sentences, long or dense paragraphs, plain words, hidden verbs, noun stacks, double negatives, and acronyms never spelled out. It is drawn from write-good, the Red Hat and Microsoft style guides, and Vale's Std and Voices packages. The HiddenVerbs swaps and part of the PlainWords swaps come from [PlainLanguage](https://github.com/vale-cli/PlainLanguage) (MIT; the license ships with the pack in `NOTICE`). ParagraphReadingEase scores per paragraph on vale 3.21 or newer; older builds score the whole document:

AcronymFirstUse, AIVocabulary, AphoristicClosure, AssistantArtifacts, BoldOveruse, ChatGPTArtifacts, CitationArtifacts, ClosingRitualPhrases, CollaborativeArtifacts, ContractionAvoidance, CopulaAvoidance, CurlyQuotes, DashSubstitute, DoubleNegative, EmbodiedEmotionCliche, EmDashOveruse, EmojiDecoration, ExcessiveHedging, FalseBothSidesHedge, FalseConcession, FalseRanges, FalseVulnerability, FillerBoilerplate, FillerPhrases, FiveParagraphStructure, FormulaicChallenges, FragmentedHeader, GenericConclusion, HashtagStuffing, HiddenVerbs, HyphenatedPairOveruse, ImportanceFlag, InfomercialHooks, InlineHeaderList, KnowledgeCutoff, LetsConstructions, NarratorMoralizing, NegativeParallelism, NotabilityInflation, NoTradeoffPromise, NounStack, ParagraphLength, ParagraphReadingEase, ParticipialTailExtended, PassiveVoice, PersuasiveAuthority, PlainWords, PromotionalVocab, QuietAcceptanceEnding, RhetoricalTransitions, RuleOfThree, SentenceLength, SignificanceInflation, Signposting, StockSensoryImagery, SuperficialIng, Sycophancy, TailingNegation, TitleCaseHeadings, UnfilledPlaceholders, UTMParameters, VagueAttribution

Rule metadata (ID, category, severity, rationale, before/after examples) comes from `# humanizer-*` comment headers in each YAML file, served by both the CLI (`rules explain`) and the MCP tools.

### Simplified Technical English (STE) style

**Experimental.** The STE style, the `ste` command, the `procedure` and `description` profiles, the `repo` and `path` parameters of `humanizer_detect`, and the generated glossary rule are new and may change or go away. The default detect path is not affected.

A second style checks messages that one agent writes for another: task briefs, steps, status reports. It follows Simplified Technical English (STE), the controlled language that the AeroSpace and Defence Industries Association of Europe (ASD) publishes as ASD-STE100 for maintenance manuals. Six rules live under `internal/rules/vale/styles/STE/`, and humanizer generates a seventh for each repo:

| Rule | Profiles | Flags |
|---|---|---|
| ProcedureSentenceLength | procedure | A sentence over 20 words |
| DescriptionSentenceLength | description | A sentence over 25 words |
| ParagraphSentences | both | A paragraph with more than six sentences |
| OneInstruction | procedure | Two instructions joined with "and then" |
| IngForm | both | A verb in the -ing form, minus a list of technical nouns |
| AuxiliaryChain | both | A helping-verb chain: will be, has been, have been, had been, being (IngForm leaves "being" to this rule) |
| Glossary | both | A synonym that a CONTEXT.md glossary bans, at suggestion level |

An STE profile picks the rule set: `procedure` for instructions, `description` for reports and summaries. Each rule names its profiles in a `# humanizer-profile` header. The default detect path never loads the STE style, so `humanizer detect` and a `humanizer_detect` call without a profile report what they did before.

The Glossary rule is not embedded. Given a repo path, humanizer reads every CONTEXT.md under it and skips dot-directories, `vendor`, `node_modules` and `testdata`. Each synonym on an `_Avoid_:` line becomes a case-insensitive substitution to its bold term. A glossary scopes a word to one sense, so a Glossary hit asks you to check the sense. It isn't an error.

A CONTEXT.md applies to its own directory and everything below it, and the root one applies to the whole repo. The rule for a file holds only the glossaries on that file's path. A word that `services/present/CONTEXT.md` bans isn't flagged in `tools/`. A word that one glossary bans isn't flagged where a glossary on the file's path defines it as a term. Text with no location in the repo, such as stdin without `--path`, gets every glossary, and a synonym that is a term in any of them is dropped.

The generator skips what the rule could never match, with a warning on stderr and in the `notes` field of the JSON. An unclosed `(` makes the rest of its line a note. A synonym that starts or ends with a non-word character, such as `--force` or `[x]`, is skipped too, because vale wraps every swap key in word boundaries.

Version one has known limits. It has no noun-cluster rule, and the official STE dictionary is not vendored. IngForm is a regex, so an -ing noun outside its exceptions list still fires.

### Text-type profiles

**Experimental.** The names, the caps and the `profile` option may change or go away.

A chat message needs shorter sentences and paragraphs than a design doc. A text-type profile runs the whole Humanizer pack with length caps for one type of text. The statistical detector adds limits on the text as a whole:

| Profile | For | Words in a sentence | Words in a paragraph | Whole text (statistical) |
|---|---|---|---|---|
| `message` | chat messages and comments | 25 | 70 | at most 120 words, no headings or bold |
| `blog` | blog posts | 30 | 150 | mean sentence length at most 18 words, nine in ten sentences at most 32 words, at most 3 headings per 1000 words, no question headings, no section ending of 6 words or fewer |
| `doc` | READMEs, guides and design docs | 30 | 150 | none |
| `pr` | pull request descriptions | 25 | 70 | none |

The caps change SentenceLength and ParagraphLength only. Every other rule reports what it reports without a profile, and a finding from a capped rule names the cap. `blog` and `doc` have the same caps as a run without a profile today.

A full check of one type of text takes two runs, because the two paths look at different things:

```bash
humanizer detect --profile message reply.md
humanizer detect --profile message --statistical reply.md
```

Over MCP, pass `profile` to `humanizer_detect` or `humanizer_detect_file`, and to `humanizer_detect_statistical`. A text-type profile runs no glossary, so `repo` or `path` with one is an error. An STE rule ID with one is an error too, and so is an STE profile on the statistical path.

The whole-text checks are these. Each finding states the measured value and the limit:

| Finding | Profile | Fires on | Level | Sample it needs |
|---|---|---|---|---|
| `Humanizer.MeanSentenceLength` | `blog` | a mean sentence length over the limit | warning | 10 sentences |
| `Humanizer.LongSentenceShare` | `blog` | a 90th percentile of sentence length over the limit | warning | 10 sentences |
| `Humanizer.HeadingRate` | `blog` | too many headings of level 2 and deeper per 1000 words | suggestion | 500 words |
| `Humanizer.QuestionHeading` | `blog` | a heading of level 2 or deeper that ends in a question mark | suggestion | none |
| `Humanizer.ShortSectionEnding` | `blog` | a section that ends in a paragraph with a short last sentence, one finding per section | suggestion | 2 sentences in the section |
| `Humanizer.WordBudget` | `message` | more words than the budget, list lines and headings included; `--max-words` or `max_words` sets another one | warning | none |
| `Humanizer.MarkupInMessage` | `message` | a heading, or `**bold**` or `__bold__` text | suggestion | none |

These checks read the text as markdown. Frontmatter, fenced code, headings, lists, table rows, images, blockquotes, lines of HTML tags, HTML comments and link definitions are not prose. The sentence lengths and the heading rate leave their words out. A line that continues a list item is part of the list. A heading can be `## Heading` or a line underlined with `===` or `---`.

The word budget is the exception. It counts every word a reader reads: paragraphs, lists, headings, table cells and blockquotes. A link counts as its text, and a URL as one word. Fenced code, frontmatter, images, HTML tags, comments and link definitions do not count.

A section that ends in a list, a table, an image, a blockquote or a code block gets no ShortSectionEnding finding. Its last sentence of prose leads in to that block. "e.g.", "i.e.", "etc." and "vs." do not end a sentence for this check.

The other statistical checks run on the text as it is and report the same with and without a profile.

## Install

```sh
make build && make install
```

The binary installs to `~/code/bin/humanizer`. `make install` also applies an adhoc codesign signature, which macOS 15+ requires for stdio MCP binaries.

To re-sign after a manual copy:

```sh
make resign BIN=~/code/bin/humanizer
```

### With mise

[mise](https://mise.jdx.dev) installs the released binary, macOS arm64 only:

```sh
mise use -g github:mad01/humanizer
```

mise installs the binary and nothing else. Detection also needs `vale` ([Dependencies](#dependencies)), and the skill and MCP server come from the [Claude Code plugin](#claude-code-plugin).

### From a release

Each release, tagged `vX.Y.Z`, carries the binary as `humanizer_vX.Y.Z_darwin_arm64.tar.gz`, the MCP bundle `humanizer_vX.Y.Z_darwin_arm64.mcpb`, a `checksums.txt` over both, and `checksums.txt.bundle`, a keyless cosign signature of the checksums. Verify a download before you unpack it:

```sh
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-identity-regexp '^https://github.com/mad01/humanizer/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing
```

The first command proves that this repo's release workflow wrote `checksums.txt`. The second proves that your download matches it. Releases up to 0.23.0 came from the [thismoon](https://github.com/mad01/thismoon) repo, tagged `humanizer/vX.Y.Z`.

### Claude Code plugin

```
/plugin install humanizer --marketplace mad01/humanizer
```

On a Claude Code version without `--marketplace`, add the marketplace first:

```
/plugin marketplace add mad01/humanizer
/plugin install humanizer@humanizer
```

The plugin adds the humanizer skill and registers the MCP server. It does not carry the binary: install `humanizer` first (above) and keep it on `PATH`, since the plugin starts the server as `humanizer mcp`.

### humanizer-gate mod

[humanizer-gate](mods/humanizer-gate/README.md) is a Claude Code mod, a plugin that hooks into the session. It runs `humanizer detect` on text as it leaves the session:

- A markdown file: after the write, the finding counts show in the status line.
- A pull request body or a commit message: the first send with a finding at warning level or above goes back to the model with the findings. The same text sent again passes.
- A pull request body with an error-level finding: the mod asks you first.

It is a plugin of its own, beside the `humanizer` plugin:

```
/plugin install humanizer-gate --marketplace mad01/humanizer
```

On a Claude Code version without `--marketplace`:

```
/plugin marketplace add mad01/humanizer
/plugin install humanizer-gate@humanizer
```

The mod runs the binary at `~/code/bin/humanizer`, where `make install` puts it, and does not look on `PATH`. Without a binary there it checks nothing and blocks nothing.

The [pi](https://pi.dev) coding agent loads the same mod from a checkout of this repo. There it never hands findings back to the model:

```sh
pi install ./mods
```

### Dependencies

`vale` must be on `$PATH`. Install it with [mise](https://mise.jdx.dev):

```sh
mise use -g vale@3.33.2
```

Without mise, `go install github.com/vale-cli/vale/v3/cmd/vale@v3.33.2` builds it from source (cgo, so it needs a C compiler). The style pack is tested with that version.

The Humanizer style pack is embedded in the binary and extracted on first use to `~/.cache/humanizer/vale`. No separate `vale` config or style download is needed.

## Usage

### detect

Scan text for AI-writing patterns.

```sh
humanizer detect [file]
humanizer detect README.md
cat draft.md | humanizer detect
cat reply.md | humanizer detect --profile message
```

Reads from stdin when you omit the file argument or pass `-`.

| Flag | Description |
|---|---|
| `--min-severity` | Filter findings below this level: `suggestion`, `warning`, `error` |
| `--rule` | Restrict to this rule ID (repeatable, e.g. `--rule Humanizer.AIVocabulary`). An unknown rule ID is an error. With `--statistical` it takes the ID of a statistical rule; any other ID is an error, and so is a whole-text rule the profile does not run |
| `--profile` | Experimental: use the limits for this type of text (`message`, `blog`, `doc`, `pr`; see Text-type profiles above). With `--statistical` it adds the whole-text checks |
| `--statistical` | Run statistical checks instead of vale span rules (sentence uniformity, contraction rate, anaphora) |
| `--max-words` | Experimental: the word budget in place of the profile's own. Needs `--statistical --profile message` |
| `--json` | Emit findings as JSON (same shape as the `humanizer_detect` MCP tool, with a `profile` field when one ran and `notes` when the run has warnings) |

Output groups findings by file position with a severity badge (`ERR`, `WARN`, `INFO`) and a summary line with counts per level.

Statistical mode (`--statistical`) runs size-gated whole-sample checks (sentence-length uniformity, contraction rate, anaphora, heading density) rather than span-level pattern matching. Run both modes for full coverage; very short snippets return few or no statistical findings.

With `--json`, statistical mode prints the `humanizer_detect_statistical` shape. `profile` there is the voice profile of the text, so the name of a text-type profile that ran is in `text_profile`. The voice profile of such a run reads the text as markdown and has a `layout` object, as with `humanizer profile --markdown`.

### ste

Check an agent brief or report against the STE rules (see the STE style section above). The command is experimental.

```sh
humanizer ste --profile procedure brief.md
printf '%s' "$MSG" | humanizer ste --profile procedure --repo . --json
printf '%s' "$MSG" | humanizer ste --profile description --repo . --path services/present
humanizer ste glossary --repo . -o /tmp/Glossary.yml
```

| Flag | Description |
|---|---|
| `--profile` | Required: `procedure` (task briefs, steps) or `description` (status reports, summaries) |
| `--repo` | Add the STE.Glossary substitutions from the CONTEXT.md files under this path |
| `--path` | The file or directory the text belongs to, relative to the repo root or absolute, in the letter case of the checkout; only the glossaries on its path apply. Defaults to the file argument; stdin without it gets every glossary |
| `--min-severity` | Filter findings below this level; `warning` drops the Glossary suggestions |
| `--json` | Emit the `humanizer_detect` payload, with the `profile` that ran and the warnings in `notes` |

Exit codes: 0 clean, 1 findings, 2 error. Integrations parse the `--json` payload, not the exit code.

`ste glossary` prints the generated rule, or writes it to the `-o` file, so you can see what a repo bans. With `--path` it prints the rule for that location. A run with a repo glossary takes tens of milliseconds on this repo, so a hook can call it on every message.

### judge

Send text to an LLM for a whole-passage AI/human verdict. This is the fuzzy complement to `detect`: span rules and statistics catch mechanical tells, while the judge reads the passage the way a human reader does.

```sh
humanizer judge draft.md
cat draft.md | humanizer judge --json
```

The backend comes from the environment. `HUMANIZER_BACKEND` forces one; otherwise the first configured provider wins. `LITELLM_BASE_URL` selects a LiteLLM proxy, self-hosted or a company gateway, on model `claude-haiku-5-5`, with `LITELLM_API_KEY` sent as a bearer token when set. Otherwise `OPENROUTER_API_KEY` selects OpenRouter on model `anthropic/claude-haiku-5.5`. Both make the same OpenAI-compatible chat-completions call; only the host, the auth, and the model alias differ, so a proxy that names Haiku 5.5 differently needs `HUMANIZER_MODEL`. Without a provider the command fails, and everything else in humanizer keeps working offline.

`humanizer judge` reports its status to terminals that implement the Program Status Protocol (OSC 7501). An unfocused tab then shows when the verdict is in or the call failed.

| Flag | Description |
|---|---|
| `--backend` | Force an LLM backend (`litellm`, `openrouter`); default auto-detects from env |
| `--model` | Override the backend's default model id (also settable via `HUMANIZER_MODEL`) |
| `--clarity` | Report unclear spots with a plainer wording for each, instead of a verdict |
| `--json` | Emit the result as JSON (same shape as the `humanizer_judge` MCP tool, or `humanizer_clarity` with `--clarity`) |

The verdict is `likely_ai`, `likely_human`, or `mixed`, with a confidence score, concrete signals, and a one-line summary. Confidence is a 0-1 fraction reporting how sure the judge is of the verdict it gave, not how machine-written the text is. A terse changelog can be confidently human at 0.5 because the genre explains everything the judge could point at. The rubric makes the model derive that number from the signals it listed, so short or genre-bound passages score lower than long ones full of quotable evidence. Verdicts are advisory: treat flagged sections as rewrite targets alongside detect findings, not as ground truth.

With `--clarity` the judge answers another question: where does the wording make a reader stop? It gives no verdict.

```sh
humanizer judge --clarity draft.md
```

Each finding has a line, a kind, the exact words, the problem and a plainer wording to use. There are two kinds:

- `figure_of_speech`: a picture or an idiom where a literal phrase says the same.
- `name_change`: one thing gets a second name, so it reads as two things.

The mode finds about half of the unclear spots ([measured](evals/judge/clarity/README.md)), so no findings does not prove the passage clear. humanizer looks up every quote in your text. It drops a finding whose quote is not there and counts it in a note on stderr (`notes` in the JSON). The exit code is 0 with findings present, as it is for a verdict. Use this mode on prose a person will read, not on fiction. Each finding is a suggestion you may decline.

### scan

Pull the prose out of Go source and scan it. Doc comments, cobra command fields, MCP tool descriptions, error messages, and `jsonschema` struct tags are text a reader meets in help output, tool listings, and errors. None of it sits in a Markdown file where `detect` would find it.

```sh
humanizer scan --go internal/cli/detect.go
humanizer scan --go ./services/ | humanizer detect
humanizer scan --go --detect ./services/events/
```

| Flag | Description |
|---|---|
| `--go` | Extract from Go source (the only extractor so far) |
| `--detect` | Run the vale span rules over the extracted prose |
| `--holistic` | Send each file's prose to the LLM judge; skipped with a note when no backend is configured |
| `--kind` | Restrict extraction to one kind: `doc`, `cobra`, `mcp`, `error`, `schema` (repeatable) |

Without `--detect` or `--holistic` the command prints the blocks, each behind a `file:line` header, so the output pipes into `humanizer detect`. A directory argument is walked recursively: dot-directories, `vendor`, `node_modules`, and `testdata` are skipped, as are generated files (a `.pb.go` name or a `DO NOT EDIT.` header), while test files are read like any other source. Under `--detect`, vale runs once per file over that file's blocks and every finding is reported against the line of Go source it came from.

### profile

Compute a quantitative voice profile of a text sample.

```sh
humanizer profile draft.md
humanizer profile draft.md --diff reference.md
humanizer profile --markdown draft.md --diff reference.md
cat draft.md | humanizer profile --json
```

Metrics: word/sentence/paragraph counts, type-token ratio (TTR), sentence length (mean, stddev, p50, p90), punctuation densities per 100 words (em-dash, semicolon, colon, parenthesis, comma, hyphenated-pair, bold). The profile also covers contraction rate, Flesch reading ease, top bigrams, and top trigrams.

| Flag | Description |
|---|---|
| `--diff` | Path to a sample file; also print the metric-by-metric delta |
| `--json` | Emit the profile (and diff, if requested) as JSON |
| `--markdown` | Read the input and the `--diff` sample as markdown (see below) |

With `--markdown`, frontmatter, fenced code, headings, lists, table rows, images, blockquotes, lines of HTML tags, HTML comments and link definitions are left out of the prose before the metrics run. The profile gains a `layout` object: `heading_count` and `headings_per_1000_words` (level 2 and deeper; a level 1 heading is the title), `question_heading_count`, `list_line_count` and `list_lines_per_1000_words` (an item counts once, however many lines it wraps over), and `table_row_count`. Rates are per 1000 prose words. With `--diff`, the layout counts join the delta when both sides have one. The counts only measure: use them to compare a draft's layout to a reference text you pick. They aren't a detector and carry no thresholds.

### rules

List or explain the bundled detection rules.

```sh
# list all rules
humanizer rules list

# filter by category
humanizer rules list --category language

# show full metadata for one rule
humanizer rules explain Humanizer.EmDashOveruse

# list the profiles, what each is for, and its limits
humanizer rules profiles
```

`rules list` flags:

| Flag | Description |
|---|---|
| `--category` | Filter by category: `content`, `language`, `style`, `communication`, `clarity`, `ste` |
| `--json` | Emit the rule list as JSON |

`rules explain` prints the rule ID, name, category, severity, summary, profiles (STE rules only), rationale, before/after examples, and reference link.

### narrative

For fiction and story-shaped prose only; skip it for docs, PR descriptions, and Slack drafts. Print the StoryScope narrative rubric: 30 discourse-level features (thematic over-explanation, plot linearity, embodied emotion, intertextual reference) that separate human-written from AI-generated fiction. In the paper this narrative signal also survives span-level style editing. These features need a reader's judgment, not a regex, so the command only serves the rubric. Score a passage by running the judge prompt with the passage on stdin:

```sh
# human-readable rubric, grouped by theme
humanizer narrative

# score a story: judge prompt as the instruction, passage on stdin
cat story.md | claude -p --model sonnet "$(humanizer narrative --prompt)"
```

The judge prompt ends with an output contract (a final `VERDICT|confidence|features` line) and works best on a complete story or a 1,000+ word section.

| Flag | Description |
|---|---|
| `--prompt` | Print only the judge prompt |
| `--json` | Emit features, themes, prompt, and source as JSON (same shape as the `humanizer_narrative_rubric` MCP tool) |

### lint

Report invisible-Unicode and space-homoglyph watermark carriers. Reports only; it changes nothing.

```sh
humanizer lint draft.md
cat draft.md | humanizer lint --json
```

| Flag | Description |
|---|---|
| `--aggressive` | Also flag Cyrillic/fullwidth Latin confusable lookalikes |
| `--strip-emoji-glue` | Paranoid: also flag load-bearing invisibles (emoji glue, script joiners, flag tags, orthographic Cf) |
| `--json` | Emit the report as JSON |

Each hit reports a codepoint, kind (`strip`, `bidi`, `tag_chars`, `variation_selector`, `zwj_family`, `space`, `confusable`, `other_cf`), a confidence (`probable` for edit-carriers, `informational` for spaces), a count, and sample character offsets. Load-bearing invisibles (emoji ZWJ/variation selectors after an emoji base, script joiners inside complex scripts, flag tag characters, and orthographic Arabic/Syriac marks) are preserved and not flagged unless `--strip-emoji-glue` is set. Exits non-zero when any carrier is found.

### fix

Apply the scrub and emit the cleaned text.

```sh
humanizer fix draft.md               # cleaned text to stdout, stats to stderr
humanizer fix draft.md -o clean.md
humanizer fix draft.md --in-place    # overwrite, writing draft.md.bak first
```

| Flag | Description |
|---|---|
| `-o`, `--output` | Write cleaned text here (default: stdout) |
| `--in-place` | Overwrite the input file (writes a `.bak` backup first) |
| `--no-normalize-spaces` | Do not rewrite exotic spaces to U+0020 |
| `--aggressive-homoglyphs` | Risky: map Cyrillic/fullwidth Latin confusables to ASCII |
| `--nfkc` | Risky: apply Unicode NFKC normalization after the scrub |
| `--strip-emoji-glue` | Risky: strip load-bearing invisibles too |
| `--json` | Emit the stats summary as JSON on stderr |

The default is non-intrusive: it strips invisible/format controls and normalizes exotic spaces, neither of which changes a visible character. The three risky flags rewrite visible content, so they are opt-in.

### rewrite

Build (or run) a rewrite prompt for statistical watermarks, which the deterministic scrub can't touch.

```sh
# offline default: print the prompt for you (or an agent) to run
humanizer rewrite draft.md --strength humanize

# run a local Ollama model directly
export WATERMARKS_REWRITE_MODEL=llama3.2
humanizer rewrite draft.md --backend ollama -o draft.rewritten.md
```

| Flag | Description |
|---|---|
| `--backend` | `print-prompt` (default, offline), `ollama`, or `openai-compatible` |
| `--strength` | `paraphrase` (default), `humanize`, `code`, `backtranslate`, `structural` |
| `--model` | Model name (required for the model backends) |
| `--base-url` | Backend base URL (default `http://127.0.0.1:11434`) |
| `--allow-remote` | Allow non-loopback backend hosts (default: deny) |
| `--candidates` | Generate N candidates. The one that lost the fewest facts wins; among equals, the most lexically diverged |
| `--temperature` | Sampling temperature (default 0.9) |
| `--no-layer-a-after` | Skip the Layer A scrub on model output |
| `-o`, `--output` | Write the result here (default: stdout) |
| `--json-stats` | Emit the info block as JSON on stderr |

The default `print-prompt` backend calls no model; it returns the prompt so you or the calling agent produce the rewrite. The `ollama` and `openai-compatible` backends send text off-process: non-loopback hosts are refused unless `--allow-remote` (or `WATERMARKS_REWRITE_ALLOW_REMOTE=1`) is set. Redirects are refused so the API-key header can't be forwarded to an unvalidated host, and the key is read from `WATERMARKS_REWRITE_API_KEY` only, never a flag. Prefer a rewrite model different from the suspected origin; rewriting with the origin model can re-stamp the text.

After a run with a model backend, the command runs the same check as `humanizer facts` on the input and the rewrite. The list of lost and added facts goes to stderr. With `--json-stats` it is the `facts` field of the info block. With `--strength code` a renamed variable counts as a missing name.

### facts

A rewrite that reads better can also say something else. `facts` compares the text before and after a rewrite and lists the hard facts that went missing or were added. It calls no model.

```sh
humanizer facts draft.md draft.rewritten.md
pbpaste | humanizer facts --json draft.md -
```

```
missing  date    line 4     1 -> 0  2026-11-09
missing  number  line 9     2 -> 1  6,900
added    date               0 -> 1  2026-11-19
2 missing, 1 added (41 facts before, 40 after)
```

| Kind | What it matches | Read as the same |
|---|---|---|
| `number` | integers, decimals, percentages, versions, numbers with a unit or currency; both ends of a range | `1,000` and `1000`, `three` and `3`, `5%` and `5 percent`, `10ms` and `10 milliseconds` |
| `date` | dates, years, clock times | `2026-12-28` and `Dec 28, 2026`, `3 pm` and `15:00` |
| `url`, `email` | web and email addresses | |
| `code` | inline code and fenced blocks, compared exactly | a block with another indent or language tag |
| `quote` | text of four words or more in double quotes, compared exactly | other line breaks, curly and straight marks, a final comma or period |
| `name` | capitalized words that do not start a sentence, acronyms, and identifiers such as `humanizer_detect`, `internal/rules/vale.go` or `MAD-12` | |

A fact that stood twice and now stands once is missing too, and the output shows both counts. So a name that became "it" is on the list. The check compares facts and not meaning: "rose 5%" and "fell 5%" pass.

It can miss a fact. A name that only ever starts a sentence is found without its first word, or not at all when it is one word. "one" and "zero" are not facts of their own. `org/repo` with plain words on both sides of one slash reads as a choice, like "read/write".

| Flag | Description |
|---|---|
| `--json` | Emit the result as JSON (same shape as the `humanizer_fact_diff` MCP tool) |

Exit codes: 0 nothing missing, 1 a fact is missing, 2 error. An added fact alone does not fail the check. Read it anyway, because an added number is an invented one until you know its source.

### doctor

Check that humanizer can run on this machine.

```sh
humanizer doctor
```

It prints one line per check: `vale` and its version, the style pack cache, and the judge backend. It only reads: it extracts nothing and never calls the judge's provider. Exit codes: 0 all checks passed, 1 a check failed. A judge with no backend is a note, not a failure. `humanizer docs` prints the operating doc with the fix for each failure.

### version

Report which build is installed.

```sh
humanizer version              # bare version token
humanizer version -o json      # version, commit, tag, build_time
```

Plain output is the version and nothing else, so a probe can read the line as-is. The JSON form is the four-key build metadata object, with each key present and `""` for anything the build didn't stamp.

## MCP

```sh
humanizer mcp
```

An MCP host such as Claude Code launches this; don't run it by hand in normal use. On a standalone install, register it once:

```sh
claude mcp add --scope user humanizer -- humanizer mcp
```

On a ralph-managed machine, skip the manual command: MCP registration is machine-private wiring that ships from the consuming repo's companion recipe ([thismoon ADR-0006](https://github.com/mad01/thismoon/blob/main/docs/adr/0006-recipe-layering-and-platform-deps.md)).

The server uses the [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) and communicates over stdio. It exposes sixteen tools:

| Tool | Description |
|---|---|
| `humanizer_status` | Health check: vale installed, version, cache dir, rule count |
| `humanizer_detect` | Scan text for AI-writing patterns; `profile` sets the caps for a type of text or runs the STE rules, `repo` adds the STE glossary, `path` scopes it (all experimental) |
| `humanizer_detect_file` | Scan a `.md`, `.markdown` or `.txt` file on disk; takes the same `profile`. Another file type gets a note instead of findings (sandbox: prose and Go files under the srt settings' `allowRead` roots only) |
| `humanizer_scan_go` | Extract prose from Go source and scan it; findings map back to Go source lines |
| `humanizer_detect_statistical` | Whole-sample statistical checks (sentence uniformity, contraction rate, anaphora); `profile` adds the whole-text checks for a type of text, `max_words` sets the word budget of a `message` (experimental) |
| `humanizer_rules_list` | List all detection rules |
| `humanizer_rules_explain` | Full metadata and examples for one rule |
| `humanizer_narrative_rubric` | StoryScope narrative rubric and judge prompt for LLM-judged fiction detection |
| `humanizer_judge` | Whole-passage LLM verdict via the configured backend (needs a key and network egress) |
| `humanizer_clarity` | Unclear spots with a plainer wording for each, via the same backend (needs a key and network egress) |
| `humanizer_voice_profile` | Quantitative voice profile of a text sample; `markdown` adds the layout counts |
| `humanizer_voice_diff` | Metric-by-metric delta between two samples; `markdown` adds the layout counts to both and to the diff |
| `humanizer_lint` | Report invisible-Unicode / space-homoglyph watermark carriers (offline) |
| `humanizer_fix` | Scrub those carriers; returns cleaned text + stats (offline) |
| `humanizer_rewrite` | Build a rewrite prompt for statistical watermarks (offline; network backends are CLI-only) |
| `humanizer_fact_diff` | List the hard facts a rewrite lost or added (offline) |

The consuming repo registers the server with the MCP host; in that setup it runs under an srt sandbox (see Sandbox below).

### Sandbox

The consuming repo's registration wrapper runs the MCP server under anthropics/sandbox-runtime (srt), launched through `srt-run` with the settings file `~/.config/srt/humanizer.json`. The sandbox applies only when the MCP host launches the server; the CLI commands (`detect`, `profile`, `rules`) run without any sandbox.

What the sandbox denies:

- Network, except the backend host `humanizer_judge` and `humanizer_clarity` call, which is on srt's hostname allow-list. Detection itself runs fully offline; the settings allow no listener.
- All `$HOME` reads, denied by default except specific paths: the install dir (the binaries), `~/.cache/humanizer` (the extracted style pack), and `.md`/`.markdown`/`.txt`/`.go` files under the settings' `allowRead` roots (for `humanizer_detect_file` and `humanizer_scan_go`).
- All `$HOME` writes, restricted by the settings' `allowWrite` to `~/.cache/humanizer` and system temp.

`humanizer_detect` with `repo` walks the repo for CONTEXT.md files, so it works only under the roots the settings grant. Elsewhere it returns an error whose `use_instead` field names the `humanizer ste` command, which runs unsandboxed.

This means `humanizer_detect_file` and `humanizer_scan_go` work only on files under the `allowRead` roots the settings grant. For anything else (e.g., a file under `~/Desktop`), pass the content as text via `humanizer_detect` instead; `humanizer_scan_go` has no such fallback, so use the CLI's `scan --go`, which runs unsandboxed.

If you add a runtime file or network need, update the consuming repo's srt settings (`~/.config/srt/humanizer.json`); a code change alone isn't enough.

## Configuration

The style pack extracts to `~/.cache/humanizer/vale` on first use. To override the cache location, set `HUMANIZER_CACHE_DIR` or `XDG_CACHE_HOME`. An STE run writes its own config, a copy of the STE style, and any repo glossary to `ste/<key>/` inside that directory. The key is `default` without a glossary and a hash of the glossary otherwise. Each run touches its own run dir and removes the run dirs that no run used for seven days. Old glossary revisions go away, and any number of scopes can stay in use. A run with a text-type profile writes its config, `.vale.<profile>.ini`, beside the pack's own. Deleting the cache directory is safe.

## Where things live

| File | What it does |
|---|---|
| `internal/rules/vale/styles/Humanizer/*.yml` | One YAML file per rule. Add or edit rules here. |
| `internal/rules/vale/styles/STE/*.yml` | The STE rules; each names its profiles in a `# humanizer-profile` header. |
| `internal/rules/profile.go` | The profile table (names, kinds, caps, whole-text limits), the profile rule filter, and the vale config of a text-type profile. |
| `internal/rules/ste.go` | The per-glossary STE run directory. |
| `internal/glossary/` | Turns the `_Avoid_` lines of CONTEXT.md files into the STE.Glossary substitution rule. |
| `internal/rules/embed.go` | Embeds the `vale/` tree into the binary; extracts to `~/.cache/humanizer/vale` on first use. |
| `internal/rules/vale.go` | Runs the `vale` subprocess against extracted rules, parses JSON output. |
| `internal/rules/metadata.go` | Parses `# humanizer-*` headers from each YAML for `rules list`/`explain`. |
| `internal/goscan/` | Go source prose extraction: `Scan`/`ScanSource` return the blocks, `Render` joins one file's blocks into a document plus the line map back to source. |
| `internal/voice/profile.go` | Sentence stats, punctuation densities, contraction rate, Flesch ease. |
| `internal/voice/mdlines.go`, `markdown.go` | The markdown reader: a kind for each line, then the prose, the sections and the layout counts. |
| `internal/voice/statistical.go` | Statistical AI-signal detectors (size-gated). |
| `internal/voice/wholetext.go` | Whole-text checks of a text-type profile, and `CheckText`, which both front ends call. |
| `internal/voice/diff.go` | Metric-by-metric diff between two profiles. |
| `internal/scrub/scrub.go` | Invisible-Unicode/homoglyph carrier tables, `Inspect` (lint) and `Clean` (fix). |
| `internal/rewrite/` | Rewrite prompt builder, candidate selection, and the hardened HTTP backends. |
| consuming repo's `~/.config/srt/humanizer.json` | srt settings for the MCP server's sandbox (machine-private wiring, kept beside the MCP registration). |

Module path: `github.com/mad01/humanizer`. The shared packages, `buildinfo` among them, come from the [`github.com/mad01/moon-kit`](https://github.com/mad01/moon-kit) module.

## Develop

**Adding or editing a rule:**

1. Copy an existing `.yml` from `internal/rules/vale/styles/Humanizer/` as a template.
2. Edit the rule, keeping the `# humanizer-*` comment block intact (used by `rules explain`).
3. Give the rule a `tests:` list, as the last key of the file, with a case it must fire on and a case it must leave alone. NounStack.yml has examples.
4. Run the tests: the metadata tests parse every YAML and catch malformed headers, and the case test runs `vale test`.
5. Measure the rule on human text with the [hit-rate runner](evals/hitrate/README.md). One that fires on more than about one text in five is too wide.
6. Check that `vale` picks it up: `humanizer detect --rule Humanizer.YourRule testdata/ai_sample.md`
7. Build and install: `make build && make install`

**Change-and-see loop:**

```sh
# Edit a rule YAML, then:
make test
humanizer detect testdata/ai_sample.md
humanizer detect --statistical testdata/ai_sample.md
humanizer rules list

# For MCP changes, also install and verify:
make install
claude mcp list
```

**Tests:**

```sh
make test
# or: go test ./...
```

The test suite includes metadata validation for every YAML header, the cases in the rule files, and concurrent-detection race checks. The tests that need `vale` are skipped when it is not installed.

## Docs

- [architecture](architecture.md): internal structure and data flow
- [operating](operating.md): runtime behavior, failure modes, first moves
- [why](why.md): why this component exists
- [config](config.md): configuration reference
