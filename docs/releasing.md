# Releasing

Releases cut themselves on merge to main, with no manual tagging. [release-please](https://github.com/googleapis/release-please) reads the conventional commits on main and keeps one release PR open while there are releasable changes. When that PR merges, it tags `vX.Y.Z` and creates a GitHub Release. The `artifacts` job in `.github/workflows/release.yml` then builds, signs and uploads the files.

## Version bumps

- `fix:` bumps the patch version.
- `feat:` bumps the minor version.
- `feat!:` (or a `BREAKING CHANGE:` footer) bumps the major version.
- `chore:`, `docs:`, `ci:` and the like cut no release.
- A commit that changes only files under `mods/` cuts no release, whatever its type: `exclude-paths` in `release-please-config.json` skips it. A mod carries its own version in its `plugin.json`.

The current version lives in `.release-please-manifest.json`. release-please owns it, `CHANGELOG.md`, and the `version` field in `.claude-plugin/plugin.json`; don't edit any of them by hand.

Squash is the default merge: the PR title becomes the one commit release-please reads, so the title carries the type. A rebase merge keeps each commit, and release-please reads each one.

## The release PR

1. A releasable commit merges to main.
2. release-please opens or updates the release PR. It holds the version bump and the new `CHANGELOG.md` entry.
3. The `release PR auto-merge` job turns on auto-merge, so the PR lands once `ci-ok` passes. Turning auto-merge off on the PR holds the release until the next push to main turns it back on.
4. The merge tags `vX.Y.Z`, creates the GitHub Release, and runs the `artifacts` job.

To rebuild the files of a release that exists, run the `release` workflow by hand (Actions, release, Run workflow) on main with the tag, for example `v0.24.0`. The job first checks that the release exists.

## Artifacts

Each release carries:

- `humanizer_vX.Y.Z_darwin_arm64.tar.gz`: the binary, built on a macOS arm64 runner with `-trimpath` and `CGO_ENABLED=0`.
- `humanizer_vX.Y.Z_darwin_arm64.mcpb`: the MCP bundle, the same binary packed with `server.json` by `.github/scripts/mcpb-pack.sh`.
- `checksums.txt`: the sha256 of both files.
- `checksums.txt.bundle`: a cosign keyless signature over `checksums.txt`, signed with the workflow's GitHub OpenID Connect (OIDC) identity.

The MCP bundle is also released a second time, alone, under the tag `mcpb-humanizer-X.Y.Z`. That release is never marked latest. The MCP registry entry points at it, so a re-run of the `artifacts` job never changes the file the registry names. The last step publishes `server.json` to the MCP registry with a pinned `mcp-publisher`.

The build sets the four variables of the `github.com/mad01/thismoon/buildinfo` package, the same ones `buildinfo.mk` sets for a local build:

| Variable | Release build |
|---|---|
| `Version` | `vX.Y.Z-<short sha>` (a local build sets the short sha alone) |
| `Commit` | the full sha the tag points at |
| `Tag` | `vX.Y.Z` |
| `BuildTime` | UTC, RFC 3339 |

`humanizer version -o json` prints all four, so a downloaded binary says which release it came from.

## Verifying a download

```sh
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-identity-regexp '^https://github.com/mad01/humanizer/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt

shasum -a 256 -c checksums.txt --ignore-missing
```

The first command proves this repo's release workflow produced `checksums.txt`. The second proves the download matches it.

## Repo settings and secrets

The workflows depend on this repo configuration:

- Auto-merge on: the repo setting "Allow auto-merge" must stay on, or the `release PR auto-merge` job fails.
- Squash and rebase merges only: merge commits are off, in the repo settings and in the `main` ruleset.
- `ci-ok` is the one required check on `main`. It fails when any CI job fails, so the ruleset names it and nothing else.
- Actions are limited to GitHub-owned and verified actions plus `golangci/golangci-lint-action`, `googleapis/release-please-action` and `sigstore/cosign-installer`, each pinned to a full commit SHA. A new third-party action needs a new entry in that list.
- Two release secrets in the `release` environment (Settings, Environments): `RELEASE_APP_ID` and `RELEASE_APP_PRIVATE_KEY`. The environment runs from `main` only, so a workflow on another branch cannot read the key. release-please runs on a token minted per run from a GitHub App, not on `GITHUB_TOKEN`. The default token cannot open PRs without a repo-wide Actions toggle, and PRs it opens never run `ci.yml`. The minted token expires within the hour.
- Dependabot security updates on. `.github/dependabot.yml` adds weekly version updates, one grouped PR per ecosystem, at least three days after a release. `github.com/mad01/thismoon` skips that wait.
- Private vulnerability reporting on: `SECURITY.md` sends reports there.

To set up the App (again, if it is ever lost):

1. Create a GitHub App under the account that owns the repo. Turn the webhook off and limit it to this account.
2. Give it repository permissions Contents, Pull requests and Issues, all read-write. Issues is for release-please's labels.
3. Note the App ID and generate a private key (a `.pem` file).
4. Install the App on this repo.
5. Store the App ID as `RELEASE_APP_ID` and the whole `.pem`, `BEGIN` and `END` lines included, as `RELEASE_APP_PRIVATE_KEY`. Both are secrets of the `release` environment, not of the repo.

## Where release-please started

The history before 0.24.0 came with the code from the [thismoon](https://github.com/mad01/thismoon) repo, where releases were tagged `humanizer/vX.Y.Z`. `CHANGELOG.md` lists them up to 0.23.0. Two settings kept release-please from drafting a release out of commits that had already shipped:

- `.release-please-manifest.json` started at `0.23.0`.
- `bootstrap-sha` in `release-please-config.json` names the last commit of the imported history. release-please read only the commits after it.

`bootstrap-sha` mattered only until 0.24.0, the first release from this repo. Since then release-please starts from the newest release on main. The tag `v0.23.0` sits on the last imported commit so that the 0.24.0 changelog link has a start point; it has no GitHub Release here.
