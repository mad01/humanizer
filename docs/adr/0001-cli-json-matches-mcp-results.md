# ADR-0001: humanizer's CLI JSON output and its MCP results share one shape

Moved from thismoon [ADR-0057](https://github.com/mad01/thismoon/blob/main/docs/adr/0057-humanizer-cli-json-matches-mcp-results.md) when humanizer left that repo.

**Date:** 2026-08-27
**Status:** Accepted

**Scope:** `internal/cli`, `internal/mcpserver`, and the payload types in
`internal/rules`, `internal/voice` and `internal/narrative`. Recorded from the code on 2026-12-06; the decision
is older.

## Context

humanizer has two front ends over the same internal packages: the CLI and
the MCP server (`architecture.md`). Several CLI commands
have a `--json` flag, and for each of them an MCP tool does the same job.

Until 2026-08-27, `humanizer detect --json` printed a bare array of
findings, while `humanizer_detect` returned an object. On that day the CLI
moved to the MCP payload and took its summary type from `rules.Summary`.
The narrative rubric (2026-08-31) and `humanizer_scan_go` (2026-09-01)
followed the same rule when they were added. The statistical finding has
used the vale finding's field names since humanizer came into the thismoon
repo on 2026-07-07.

The alternatives were not recorded.

## Decision

- A CLI command's `--json` output is the object the matching MCP tool
  returns:
  - `detect --json` and `humanizer_detect` return `findings`, `summary` and
    `engine`. With `--statistical` the CLI matches
    `humanizer_detect_statistical`, which adds `profile`, the voice profile
    of the text.
  - A run with a profile adds `profile`, the name of the one that ran, on
    both sides: `detect --profile`, `ste`, `humanizer_detect` and
    `humanizer_detect_file`. Until 2026-12-28 only `ste --json` had it. A
    run without a profile leaves the field out. On the statistical path the
    name is in `text_profile`, because `profile` there is the voice profile.
  - Warnings about a run are in `notes` on both sides: `detect --json`,
    `ste --json`, `humanizer_detect` and `humanizer_detect_file`. A run
    without a warning leaves the field out. Until 2026-12-28 only the MCP
    tools had it. The CLI still prints the warnings on stderr too.
  - `narrative --json` and `humanizer_narrative_rubric` both return
    `narrative.Rubric`.
  - `judge --json` and `humanizer_judge` both return `judge.Verdict`. Since
    2026-12-28 `judge --clarity --json` and `humanizer_clarity` both return
    `judge.Clarity`, with the dropped findings counted in `notes`.
    `TestJudgeJSONMatchesMCP` compares both pairs.
  - `facts --json` and `humanizer_fact_diff` both return `facts.Diff`
    (added 2026-12-28).
- Where both front ends can use one Go type, they do: `rules.Summary` for
  every summary (a total plus counts by severity, by category and by rule),
  and `narrative.Rubric` for the rubric.
- Every finding uses the same JSON names for the fields the kinds share:
  `rule_id`, `rule_name`, `category`, `severity` and `message`. A vale
  finding adds `line`, `column`, `match` and `link`. A statistical finding
  adds `metric`, `value` and `threshold`.
- `humanizer_scan_go` reports each file's findings in the shape that
  `humanizer_detect` and `humanizer_detect_file` return.

The code gave the reason in four comments. The CLI and the MCP server stay
interchangeable, and their results cannot drift apart. An MCP client can
fold statistical and vale findings into one list. Findings from the three
span tools are interchangeable.

## Consequences

- The finding types are declared twice with the same JSON tags:
  `rules.Finding` beside the MCP `detectFinding`, and `voice.StatFinding`
  beside the MCP `statFinding`. A field added on one side has to be added on
  the other by hand. Two tests compare the payloads through the real MCP
  server: `TestDetectStatisticalMatchesMCP` the statistical ones, and
  `TestDetectMatchesMCP` the vale ones of `detect` and `ste`.
- What would make the decision worth revisiting was not recorded.
