# review

review turns a git change into deterministic facts for a reviewer, an AI agent or a person. It states what changed, how complex it became and what to look at first. It is not a reviewer: it has no model, no judgement, no scores and no pass or fail. The same range gives the same output on every OS. It is built on [spine](https://github.com/scoutbin/spine), the shared core for scoutbin's command-line tools, and [syntax](https://github.com/scoutbin/syntax), which parses Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash.

## Status

review is in early development. The spec is a draft, and the text output may change in a minor release.

## Install

Homebrew (macOS and Linux):

```sh
brew install scoutbin/tap/review
```

npm:

```sh
npm install -g @scoutbin/review
```

Shell installer for macOS and Linux. It needs curl or wget, and it verifies the SHA-256 checksum before installing:

```sh
curl -fsSL https://raw.githubusercontent.com/scoutbin/review/main/install.sh | sh
```

Windows: run `install.ps1` from the repository root in PowerShell 5.1 or later, or in pwsh. You can also use npm.

Manual install: GitHub Releases has archives named `review_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) for darwin, linux and windows, on amd64 and arm64. Each release includes a `checksums.txt`.

Run `review version` to confirm the install.

### Installer variables

`install.sh` and `install.ps1` read these variables:

| Variable                   | Default                                                                | Purpose                                                                                       |
| -------------------------- | ---------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `REVIEW_VERSION`           | Newest release on the track                                            | Install this tag. Takes precedence over `REVIEW_TRACK`                                        |
| `REVIEW_TRACK`             | `stable`                                                               | `stable`, `alpha`, `beta` or `rc`                                                             |
| `REVIEW_INSTALL_DIR`       | `~/.local/bin` (install.sh), `%LOCALAPPDATA%\review\bin` (install.ps1) | Install directory                                                                             |
| `REVIEW_NO_MODIFY_PATH`    | Unset                                                                  | Set to `1` to stop the installer from changing PATH                                           |
| `REVIEW_DOWNLOAD_BASE_URL` | GitHub                                                                 | Mirror for release assets. Must start with `https://` or `file://`. Requires `REVIEW_VERSION` |
| `REVIEW_GITHUB_TOKEN`      | None                                                                   | Token for the release lookup, to avoid the API rate limit. Not sent with downloads            |

A track installs the newest release on its upgrade path. `rc` takes rc or stable releases. `beta` takes beta, rc or stable. `alpha` takes any prerelease or stable.

## Usage

Run review inside a git repository. Bare `review` prints the brief of everything since the default branch, uncommitted and untracked work included:

```sh
review
```

The brief is short whatever the size of the change. It has the file and symbol counts, a ranked "look at" list, one line each for API, tests and complexity, and a closing `next:` line with the `review diff` call for the same change (`--staged`, the range as typed, or a pipe of the same patch). The list puts credentials first (see below), then untracked files, then sensitive files, then removed, changed and added public API, then functions that cross a complexity threshold, then directories with changed code and no changed test, then unparsed files and large changes. It shows 10 entries, and `--all` shows the rest. Lockfiles, generated files, vendored paths, binary files and minified files are counted and their lines are never shown. Sensitive files are named by what they are, from their path or mode alone: manifests and lockfiles, CI and build files, governance files such as `CODEOWNERS`, and files made executable, symlinks and submodules. A `secrets:` line counts the credentials with a well-known format that the added lines hold, in every file including lockfiles and minified files, and never shows them: `review diff` replaces them with `[redacted <name>]`. A `sensitive:` line counts the sensitive files, and each one is in the list, skipped or not. For a git range, the dependencies added, removed or changed in `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml` and requirements files, and in `go.sum`, `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, `Cargo.lock`, `poetry.lock` and `uv.lock`, are counted on the file's line. Git or path sources, replaces, overrides, install scripts, changed integrity hashes, packages from another registry, and a lockfile that changed without its manifest are listed. For a workflow or composite action in a git range, review lists the triggers `pull_request_target` and `workflow_run` that were added, permissions that were widened, actions not pinned to a commit, untrusted event data in `run:` and `github-script` scripts, and `secrets: inherit`, each only when the change introduced it.

A brief of four commits in another scoutbin repository:

```text
review a0ac12f..bd45e91
14 files, 17 symbols changed (3 added, 1 removed, 13 modified)
look at:
  internal/rank/rank.go      function IsTest  exported, removed
  internal/hidden/hidden.go  function InGit   exported, added
  internal/hidden/           code changed, no test changed
  internal/refs/             code changed, no test changed
  internal/walk/             code changed, no test changed
  .gitignore                 3 lines changed, not parsed
api: 1 added, 1 removed, 0 signature changed
tests: 4 test files changed alongside 10 other files
sensitive: none
secrets: none
complexity: 15 functions changed, cyclomatic +14 -8, max nesting 2
unparsed: 1 file, shown as plain hunks in diff
next: review diff for the changed lines
```

`review diff` on the same range, one file:

```text
internal/app/outline.go (modified)
modified function encloses(outer, inner *symbols.Symbol) bool  cyclomatic 2 -> 4
@@ -272,3 +272,9 @@

+// encloses reports whether inner nests under outer. Two symbols on the same
+// lines, such as fields declared together, nest only when inner names outer as
+// its container.
 func encloses(outer, inner *symbols.Symbol) bool {
+	if outer.StartLine == inner.StartLine && outer.EndLine == inner.EndLine {
+		return inner.Container == outer.Name
+	}
 	return outer.StartLine <= inner.StartLine && inner.EndLine <= outer.EndLine
```

`review diff` is the drill-down. It prints the changed lines, grouped by file and then by changed symbol, with one context line above and below each run of changed lines. Comment lines directly above a symbol belong to that symbol. A removed symbol shows its signature, a deleted file shows its line count, and a run of lines that only change formatting (whitespace, table alignment, rewrapped lines, blank lines) shows as one line, `formatting only, N lines (old S-E, new S-E)`. Whitespace inside a line, and indentation in Python, YAML and Makefiles, still count as changes. Files without a grammar show plain hunks. A modified function shows `cyclomatic B -> A` when its complexity changed.

`review summary` is the brief, and bare `review` runs it. `--all` lists every fact to look at, every file, changed symbol and API change, and every changed function with its complexity before and after.

### Ranges and scopes

Both commands take one range or one scope flag.

| Call                   | Compares                                                      |
| ---------------------- | ------------------------------------------------------------- |
| `review`               | Merge base with the default branch to the working tree        |
| `review A..B`          | Commit `A` to commit `B`                                      |
| `review A...B`         | Merge base of `A` and `B` to `B`. The range of a pull request |
| `review --uncommitted` | `HEAD` to the working tree and untracked files                |
| `review --staged`      | `HEAD` to the index                                           |
| `review --unstaged`    | The index to the working tree and untracked files             |

The same forms work with `review diff`. The scope flags cannot be combined with each other or with a range. An explicit range reads commits only, not the working tree. `--root <dir>` sets the repository, which otherwise is the nearest directory above the current one with a `.git`. The default branch is the one `refs/remotes/origin/HEAD` points to, else `main`, `master`, `origin/main` or `origin/master`. If none exists, review exits 2 and asks for an explicit range; in a shallow clone, fetch the history first (`git fetch --unshallow`, or `fetch-depth: 0` in `actions/checkout`). Every output starts with a header that states what was compared.

### Piping a patch

```sh
git diff main...HEAD | review
git diff | review diff
```

With no range, no scope flag and no `--root`, review reads a unified diff from stdin when stdin is a pipe or a file. A scope flag or `--root` makes review read the repository instead, even when stdin is a pipe. `-` as the range reads stdin explicitly. A patch has no whole files, so changes are grouped by the function name git prints in each hunk header, and the brief says that symbols, API and complexity need a git range. Input over 64 MiB is an error.

### Output

Text is plain, uncoloured and line-oriented. `--comment` writes markdown. `--json` writes one document per call with a `schema` field (`review/1`). On exit 2 with `--json`, stdout holds an error document. Other global flags: `--no-color` (also set by `NO_COLOR`) and `-h` or `--help`.

Complexity is cyclomatic and nesting depth, measured only for changed functions. Only functions that cross a threshold appear in the brief. A function in a language without a table, or with a syntax error inside it, is reported as unmeasured, never as 0. Complexity never changes the exit code.

Exit codes: 0 when the range has changes, 1 when it has no files, and 2 for a usage, git or input error. A range with only skipped files exits 0.

## Numbers

[BENCH.md](BENCH.md) compares review with `git diff` on 10 fixed ranges in 5 repositories. Tokens are bytes divided by 4, rounded up.

| Output           | Tokens  | Against `git diff` (523,780) |
| ---------------- | ------- | ---------------------------- |
| `review diff`    | 359,914 | -31.3%                       |
| `review summary` | 2,259   | -99.6%                       |

All 30,564 added lines in non-skipped files appear in `review diff`. Removed lines are shown, or collapsed under a deleted file or a removed symbol. The saving is uneven: it is 5% to 19% on ranges that only add code, and over 90% on large deletions and dependency upgrades. The measurements were taken on one machine at one commit. They do not measure whether a reviewer finds more bugs.

## GitHub Action

The action installs the review binary. It does not run review.

```yaml
- uses: scoutbin/review@<ref>
  with:
    version: <tag>
```

| Input         | Default                                                       | Purpose                                                      |
| ------------- | ------------------------------------------------------------- | ------------------------------------------------------------ |
| `version`     | Newest release on the track                                   | Release tag to install. Takes precedence over `track`        |
| `track`       | `stable`                                                      | `stable`, `alpha`, `beta` or `rc`                            |
| `install-dir` | `$RUNNER_TEMP/review/bin` (Windows: `RUNNER_TEMP\review\bin`) | Install directory. Relative paths resolve from the workspace |
| `token`       | `github.token`                                                | Token for the release lookup. Not used for downloads         |

Outputs: `version` (the installed tag) and `path` (the absolute path of the executable).

## Pull request comment

`--comment` on `summary` writes the brief as a markdown comment body: a hidden marker line, a header, what to look at and the counts. Every path and name from the pull request is a code span, so it cannot render as a link, a mention or HTML. `--pr-url https://<host>/<owner>/<repo>/pull/<number>` links each file to its place in the pull request. review does not post the body and never touches the network or a token. Pipe it into `gh` to comment as yourself:

```sh
review summary --comment --pr-url https://github.com/o/r/pull/123 main...HEAD | gh pr comment 123 --edit-last --create-if-none --body-file -
```

```markdown
**review** `782505c..ec1af4a`: 16 files, 53 symbols changed (52 added, 1 modified)

#### Look at

- [`comment/comment.sh`](https://github.com/o/r/pull/123/files#diff-362e...) executable, added

#### Counts

- Tests: 3 test files changed alongside 13 other files
```

The first 10 facts are shown and the rest are folded under `N more to look at`. A count line that is missing means the count is zero, not that it was not checked.

In GitHub Actions, the comment action posts it as `github-actions[bot]`, one comment per pull request, updated in place. Run `scoutbin/review` first so review is on PATH:

```yaml
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
  brief:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@<commit>
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: scoutbin/review@<commit>
      - uses: scoutbin/review/comment@<commit>
```

The action reviews `<base sha>...<head sha>` of the pull request, so the checkout needs both commits. It supports `pull_request` only and fails on any other event: `pull_request_target` gives a write token to a workflow next to untrusted code. Inputs: `all` (default `false`, as `--all`), `token` (default `github.token`, passed to `gh` only, never to review) and `author` (the login whose comment is updated, default `github-actions[bot]`; set it when another token posts). Outputs: `comment-id` and `action` (`created`, `updated`, `unchanged` or `skipped`).

The existing comment is the first one written by `author` whose body starts with the marker line, so a comment that only copies the marker is never edited. When its body already equals the new one, nothing is written. The brief is also added to the job summary. On pull requests from forks the token is read-only: the action prints a notice and leaves the brief in the job summary.

The body is capped at 60,000 bytes and a paragraph counts what was left out. See [SPEC.md](SPEC.md) section 8.

## Behaviour

[pin.lock](pin.lock) records what a typical review run does on Linux, and CI enforces it with [pin](https://github.com/scoutbin/pin) on every change. review makes no network connections. It starts `git` and writes only to its compiled grammar cache in `~/.cache/review` (the user cache directory). The run is [scripts/pin-run.sh](scripts/pin-run.sh).

## Feedback

Report bugs and request features in [GitHub Issues](https://github.com/scoutbin/review/issues). Pull requests are not accepted. See [CONTRIBUTING.md](https://github.com/scoutbin/.github/blob/main/CONTRIBUTING.md) for what to include in a report, and [SECURITY.md](https://github.com/scoutbin/.github/blob/main/SECURITY.md) for reporting vulnerabilities.

## License

Apache-2.0. See [LICENSE](LICENSE).
