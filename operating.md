# operating humanizer

humanizer flags AI-writing patterns in prose and computes quantitative voice
profiles. It is detection first: findings are deterministic, with rule ids
and positions, and any rewriting is left to the calling agent. There is no
serve process and no daemon. Every run, CLI or MCP, is a short-lived local
process, and everything runs offline. This doc ships embedded in the
binary; print it anytime with `humanizer docs`.

## how it runs

One binary (`{{.Bin}}`, installed to ~/code/bin) with two frontends over the
same internal functions: the CLI (`humanizer detect`, `ste`, `scan`,
`profile`, `rules`, `lint`, `fix`, `rewrite`, `facts`) and an MCP stdio server
(`humanizer mcp`) that the MCP host spawns per session. Both call the same
code in-process, so CLI and MCP results never diverge.

Span detection is the one part that is not pure Go. It runs the `vale` prose
linter as a subprocess, resolved from PATH, against a Humanizer style pack
embedded in the binary and extracted to a cache directory on first use. The
statistical detector, voice profiler, watermark scrub (`lint`/`fix`) and fact
check (`facts`) are pure Go with no subprocess and keep working when vale is
missing.

`humanizer facts <before-file> <after-file>` (`humanizer_fact_diff` over MCP)
lists the numbers, dates, URLs, code, quotes and names that a rewrite lost or
added. `facts` exit codes: 0 nothing missing, 1 a fact is missing, 2 error.

Experimental: a run can take a profile, of one of two kinds. A text-type
profile (`message`, `blog`, `doc`, `pr`) fits the limits to one type of text.
A run of `humanizer detect` with one uses the same Humanizer style with other
length caps. Add `--statistical` for the limits on the whole text, such as
the word budget of a message. Those are pure Go too.
`humanizer rules profiles` lists every profile and its limits.

The other kind is for the Simplified Technical English (STE) check. It runs
with `humanizer ste`, or with `humanizer_detect` and the profile `procedure`
or `description`. That check runs the same vale binary against a second
embedded style, for messages one agent writes for another. With a repo path
it first reads every CONTEXT.md under the repo and turns the `_Avoid_` lines
that apply to the checked text into one generated substitution rule. A
CONTEXT.md applies to its own directory and everything below it; text with no
location in the repo gets all of them. `ste` exit codes: 0 clean, 1 findings,
2 error. Integrations parse the `--json` payload, not the exit
code.

## where state lives

Nothing persists between runs: humanizer reads no config file, keeps no
store, and writes no log. The one on-disk artifact is the extracted vale
style pack, default {{.StorePath}} (HUMANIZER_CACHE_DIR or XDG_CACHE_HOME
override it). A `humanizer detect` run with a text-type profile adds
`.vale.<name>.ini` beside the style pack's own `.vale.ini`: the same config
plus that profile's caps. There is one file per profile, and no other run
reads it. An STE run adds `ste/<key>/`: a config, a copy of the STE style,
and the generated glossary rule, keyed by the glossary's hash. Each STE run
touches its own run dir and removes the ones no run used for seven days. The
whole directory is a regenerable cache: a run rewrites any file that drifted
from the embedded copy, so deleting it is always safe.

## failure modes

`{{.Bin}} doctor` checks for the local causes below: vale missing from PATH
or not running, a style pack cache that cannot be written, and a judge
backend that is set but cannot be used. It only reads: it extracts nothing
and never calls the judge's provider. It exits 1 when a check fails. A cache
that is missing or out of date, another vale version than the tested one, and
a judge with no backend are notes, not failures. Run it from a shell: the MCP
server's sandbox and environment can differ from yours.

A profile is refused: each kind has its own command. `detect` takes the
text-type profiles and `ste` takes `procedure` and `description`; the error
names the command to use. `--max-words` (`max_words` over MCP) sets the word
budget of `message` and is an error with any other profile. With
`--statistical`, `--rule` takes only the rules that run checks; the error
lists the IDs or names the profile the rule needs.

MCP tools absent entirely: registration is machine-private wiring that lives
outside this component, so a session may simply not have the server
registered. On macOS a killed server is the other cause: taskgated kills a
signed binary whose provenance xattr no longer matches, which presents as
the stdio server dying at launch. Reinstall from the humanizer checkout
(`make install` at the repo root strips the xattr and re-signs), then
restart the session.

Detect fails while other tools work: the `vale` binary is missing from
PATH. Detection is the only path that needs it. Confirm with
`humanizer doctor` or `humanizer_status` (MCP); install with
`mise use -g vale@3.33.2` or
`go install github.com/vale-cli/vale/v3/cmd/vale@v3.33.2`. The style pack is
tested with that version.

A run warns that vale skipped a rule: the rule ran out of time on that text,
so its findings are missing and the other rules' findings stand. The CLI
prints the warning on stderr; `--json` and the MCP tools return it in
`notes`. Shorten or split the text and run it again.

`humanizer_detect_file` returns no findings and a note that the prose rules
did not run: they check .md, .markdown and .txt files, in lower case. Use
`humanizer_scan_go` for Go source, and pass the text of any other file to
`humanizer_detect`.

Findings differ between two machines: compare `vale --version` first. A
`go install` build prints `master` there; `go version -m "$(which vale)"`
shows its version. The user-level vale config plays no part, because humanizer runs vale with
`--no-global`.

`humanizer rewrite` fails while detection works: the `ollama` and
`openai-compatible` backends are CLI-only and need a reachable model
endpoint (loopback only unless `--allow-remote`). The default print-prompt
backend and the MCP `humanizer_rewrite` tool build the prompt offline and
are unaffected.

`humanizer judge`, `humanizer_judge` or `humanizer_clarity` fails while
detection works: the judge is the one networked path, and `judge --clarity`
and `humanizer_clarity` use it too. "No LLM backend configured" means neither
provider is set in the environment: `LITELLM_BASE_URL` (plus
`LITELLM_API_KEY` when the proxy requires one) selects a LiteLLM proxy,
`OPENROUTER_API_KEY` selects OpenRouter. An HTTP 401 or 404 from a proxy
means the key or the model alias is wrong: list the proxy's `/v1/models`
and pass the Haiku 5.5 alias it shows through `HUMANIZER_MODEL`. Under the
MCP sandbox a connection error means that host is not on the sandbox's
allow-list (`network.allowedDomains` in `~/.config/srt/humanizer.json`);
run the CLI from a shell, which is unsandboxed.

A clarity run notes that findings were dropped: the model quoted words that
are not in the text. The other findings stand. Run it again when most were
dropped.

`humanizer_detect_file` or `humanizer_scan_go` refuses a path: the MCP
server runs sandboxed and reads only .md/.markdown/.txt/.go files under the
`allowRead` roots in `~/.config/srt/humanizer.json`, plus /tmp paths. For
`humanizer_detect_file` pass the text inline via `humanizer_detect` instead;
`humanizer_scan_go` has no inline fallback, so run `humanizer scan --go`
from a shell, which is unsandboxed.

`humanizer_detect` with `repo` fails with a `use_instead` field: the sandbox
denied the walk for CONTEXT.md files. The roots the sandbox allows are the
consuming repo's choice, set in its srt settings
(`~/.config/srt/humanizer.json`), not in this binary. Run the
`humanizer ste --repo` command the error names from a shell, or call
`humanizer_detect` again without `repo`.

## version skew

There is no serve process, so skew is registered-versus-installed: after an
upgrade, a live MCP host session keeps running the stdio server it spawned
from the old binary. `humanizer version -o json` reports the installed
build; the running server advertises its own build as serverInfo.version in
the MCP handshake. When they differ, restart the MCP host session.

## first moves

1. `humanizer doctor` (vale, the style pack cache, the judge backend); `humanizer_status` over MCP covers vale when there is no shell
2. `humanizer version -o json` (which build is installed)
3. `echo "It is important to note that we delve deeper." | humanizer detect` end to end
4. If MCP tools are missing: check the host's server registration, then reinstall and restart the session
5. If the style pack looks corrupted: delete {{.StorePath}}; the next run re-extracts it
