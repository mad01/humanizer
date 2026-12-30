# `humanizer` recipe

Builds and installs the `humanizer` CLI + MCP server. Source lives in this
repo, at the root (see the root `CLAUDE.md`).

This recipe is consumed remotely: a machine's ralph config declares a
`[[recipe_sources]]` stanza pointing at this repo (source name `humanizer`),
and ralph merges the recipe with the identity `humanizer/humanizer`. The
package `working_dir` therefore names the source cache
(`~/.config/ralph/sources/humanizer`), not a dev checkout.

## Prerequisites

- `~/code/bin/srt-run`, the sandbox launcher the wrapper execs. It is a
  thismoon tool and ships from the thismoon recipe source, not from here.
- `~/.config/srt/humanizer.json`, the sandbox settings, from the consuming
  repo's companion recipe (below).
- `vale` on `PATH` for detection, and Go plus `make` to build.

## What this recipe does

- `wave = 0`: builds `~/code/bin/humanizer` before the consuming repo's MCP
  registration recipe (wave 1) points the MCP host at it.
- **`dotfiles.humanizer_skill` / `dotfiles.humanizer_codex_skill`**: symlink
  the repo-root `skills/humanizer/` dir into `~/.claude/skills/` and
  `~/.agents/skills/` so the skill ships with the tool on every machine.
- **`humanizer-mcp-sandbox.sh`**, kept executable by
  `hooks.builds.humanizer_chmod_mcp_wrapper`: the spawn wrapper the consuming
  repo's MCP registration names instead of the bare binary, at
  `~/.config/ralph/sources/humanizer/recipes/humanizer/humanizer-mcp-sandbox.sh`.
  It pulls only the judge backend vars (`OPENROUTER_API_KEY`,
  `LITELLM_BASE_URL`, `LITELLM_API_KEY`, `HUMANIZER_MODEL`) from the
  ralph-managed secrets file through `recipes/lib/provider-env.sh`, rebuilds
  the environment with an `env -i` allow-list, `cd`-s to `/`, derives the
  judge host from those vars (the host of `LITELLM_BASE_URL`, else
  `openrouter.ai`) and passes it as `SRT_RUN_ALLOW_DOMAINS`, then execs
  `~/code/bin/srt-run ~/.config/srt/humanizer.json ~/code/bin/humanizer mcp`.
  The `vale` subprocess inherits the sandbox. Without the settings file srt
  exits 1 (fail closed). A test in `internal/cli` keeps the variable list in
  step with moon-kit/llm's `llm.ProviderEnv`.
- **`recipes/lib/provider-env.sh`** is a copy of thismoon's helper, so the
  wrapper needs no thismoon checkout. `recipes/lib/provider-env-test.sh`
  exercises it.
- Public layer per thismoon ADR-0006. MCP registration, the srt settings and
  the `config.yaml` symlink are machine-private wiring and live in the
  consuming repo's companion recipe. The code roots the server may read
  differ per machine, so the access manifest is the consuming repo's;
  `examples/dotfiles/recipes/humanizer/` is one to start from. thismoon's
  `docs/SANDBOXING.md` has the triage guide.

The item keys (`packages.humanizer`, `dotfiles.humanizer_skill`,
`dotfiles.humanizer_codex_skill`, `hooks.builds.humanizer_chmod_mcp_wrapper`)
are the ones the thismoon recipe used, so the package build state carries
across the move. The recipe identity does change, from `thismoon/humanizer`
to `humanizer/humanizer`: an enable or hosts override keyed by the old
identity no longer matches.
