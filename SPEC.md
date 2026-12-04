# review - product spec

Status: `draft`. Pre-1.0, subject to change.

## 1. Purpose and users

review turns a git change into deterministic facts for a reviewer: an AI agent or a person. It states what changed, how complex it became and what a reader should look at.

review is not a reviewer. It has no LLM, no judgement, no scores and no pass/fail by default.

The scoutbin tools cover the life of a change:

| Tool      | Stage                  | Answers                                 |
| --------- | ---------------------- | --------------------------------------- |
| `explore` | during development     | Context about a codebase                |
| `review`  | before release         | Facts about a change                    |
| `pin`     | any                    | System behaviour of commands            |
| `digest`  | any                    | Facts from logs                         |

review is built on two shared modules:

- **spine:** CLI framework, releases, installers and the generated install action. spine provides the built-in commands `version`, `info`, `check` and `upgrade`. review does not reuse those names.
- **syntax:** tree-sitter grammars compiled to WebAssembly, run in a pure Go runtime. No cgo. review supports the languages of syntax: Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash.

**Problem:** A reviewer reads a diff in file order, line by line. The diff does not say which functions changed, which public API moved or whether tests changed with the code. An agent that reads a raw diff spends tokens on noise and misses structure.

**User:** an AI agent that reviews a change, and a person who wants the same facts in a terminal or a pull request.

**Job:** "Given a change, tell me what it touches and what moved, so I know where to look."

## 2. Core concepts

- **Range:** the two sides of a change, a base and a head (section 3).
- **Symbol:** a named declaration such as a function, method or type, as defined by syntax. It has a kind, a name, a signature, a container, whether it is exported and a line range.
- **Changed symbol:** a symbol that is added, removed or modified between base and head. A symbol is modified when any line of its range changed.
- **Function:** a function or method. Complexity is measured per function (section 7).
- **Skipped file:** a file review counts but does not analyse (section 4).
- **Fact:** a statement derived from the two sides alone. Same input, same fact.

## 3. Range

| Call                  | Base                                 | Head                                          |
| --------------------- | ------------------------------------ | --------------------------------------------- |
| `review <cmd>`        | Merge base of `HEAD` and the default branch | The working tree, uncommitted work included |
| `review <cmd> A..B`   | Commit `A`                           | Commit `B`                                    |
| `review <cmd> A...B`  | Merge base of `A` and `B`            | Commit `B`                                    |

- The default branch is the branch `refs/remotes/origin/HEAD` points to. Without it, `main`, then `master`, then `origin/main`, then `origin/master`. If none exists, review exits 2 and asks for an explicit range.
- The working tree includes staged and unstaged changes to tracked files and untracked files that are not ignored.
- `A...B` is the range of a pull request, as GitHub shows it.
- An explicit range compares commits only. The working tree is not read.
- Refs are resolved to SHAs once, up front. Everything after that uses the SHAs.
- Output always states the base and head SHAs. When the working tree was included, it says so.
- A repository without a merge base (an unrelated history or a shallow clone) is an error that says so and names the explicit range as the way out.
- `-` as the range reads a unified diff from stdin (section 3.1).
- `--root <dir>` sets the repository. Otherwise review walks up from the current directory to the first directory with `.git`.

### 3.1 Patch from stdin

```sh
git diff | review diff
git diff main...HEAD | review summary
```

- With no range argument and stdin that is a pipe or a file, review reads a unified diff from stdin. `-` as the range does the same explicitly. A terminal on stdin means the default range.
- The input is the diff as `git diff` writes it. A plain `diff -u` patch is accepted too.
- The output depends on the input alone. review does not read the repository, so it works on a patch from anywhere.
- A patch holds only changed lines and some context, not whole files. Changes are grouped by the function name git puts in each hunk header, not by parsed symbols. Complexity and API changes are not available, and the output says so.
- What a patch reduces to:
  - Skipped files (section 4) are dropped and counted.
  - `index` lines, file mode lines and context lines are dropped.
  - Pure renames and mode changes become one line each.
  - A deleted file becomes one line with its removed line count. Its body is not shown.
  - Binary file changes become a count.
- Input over 64 MiB is an error. Empty input means no changes.

## 4. Git and parsing

- git runs with a fixed argument list and never through a shell.
- Refs are passed after `--end-of-options`.
- Hunks come from `git diff --no-ext-diff --no-textconv --histogram -U0 --find-renames`. User diff drivers and git settings cannot change the output.
- The content of both sides is read through one `git cat-file --batch` process. In the default range, the head side is read from the working tree instead. Symlinks are not followed.
- Both sides of every changed file are parsed with syntax.
- A renamed file keeps its symbols: base and head are matched under the old and the new path.
- A file that does not parse, has no symbols or is in a language without a grammar falls back to plain hunks in `diff`. A file with syntax errors is `partial`: symbols outside the broken region are used.

**Skipped files.** These are counted and never shown:

- Lockfiles, such as `go.sum`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, `Cargo.lock` and `poetry.lock`.
- Generated files: a header line matching `Code generated ... DO NOT EDIT.`, or a path with the `linguist-generated` attribute in `.gitattributes`.
- Vendored paths: `vendor/`, `node_modules/` and paths with `linguist-vendored`.
- Binary files and minified files.

The counts by reason appear in every output, so a reader knows what was left out.

## 5. Commands

| Command                 | Question it answers                 | Output                                                                                     |
| ----------------------- | ----------------------------------- | ------------------------------------------------------------------------------------------ |
| `review diff [range]`    | "What changed, by symbol?"          | A condensed diff grouped by changed symbol. The main input for an AI reviewer              |
| `review summary [range]` | "Where do I start reviewing?"       | A brief: counts, what to look at first, API changes and whether tests changed. The default command |
| `review comment [range]` | "Put the summary on the pull request." | Renders `summary` as a pull request comment and creates or updates it. GitHub only. Opt-in |

`review` without a command, and a patch piped to `review`, run `summary`. `diff` is the drill-down for the changed lines.

spine adds `--json`, `--no-color` and `-h`. Every command takes `--root`. `summary` also takes `--all`.

### diff

- Groups changes by file, then by changed symbol in source order.
- Each symbol shows its status (`added`, `removed`, `modified`), kind, container, name and signature, and the changed lines inside it.
- A removed symbol shows its signature and line range, not its body.
- A deleted file shows its path and line count, not its body.
- Files that do not parse or have no symbols show plain hunks.
- Lines of a modified symbol that lie outside any changed hunk are not shown.

### summary

The brief is short whatever the size of the change. It holds counts, a ranked list of what to look at, and one line per aggregated fact:

```text
review <header>
14 files, 23 symbols changed (5 added, 2 removed, 16 modified), skipped: 1 lockfile
look at:
  internal/auth/session.go  method Store.NewSession  exported signature changed
  internal/api/handler.go   function Delete          exported, removed
  internal/auth/            code changed, no test changed
api: 2 added, 1 removed, 1 signature changed
tests: 3 test files changed alongside 11 other files
complexity: not available yet
next: review diff for the changed lines
```

- **Counts:** files, and for a range the symbols changed by status. Files deleted as a whole count in one line, `deleted: N files, M lines removed`, and not in the list.
- **Look at:** the facts a reviewer reads first, ranked by kind, then by path, then by line: exported symbols removed, exported symbols whose signature changed, exported symbols added, then directories with changed code and no changed test, then the unparsed files with the most changed lines. Complexity facts rank after the API facts once they exist. The list shows 10 facts and ends with `+N more, use --all` when there are more. Files deleted as a whole add no facts.
- **Directories without a test:** a directory is a package. A package is tested when a changed test file is in it, or below a test directory whose path from that directory ends the package path, as `test/app/x_test.go` covers `internal/app`. A file is a test file by its name or directory pattern for the language (`*_test.go`, `*.test.ts`, `test_*.py`, `tests/`, `src/test/` and similar). Only files with a grammar count as code.
- **API changes:** counts of exported (public) symbols that were added, removed or changed signature. The exported rule is the one syntax applies for each language.
- **Tests:** whether test files changed alongside other files. review reports the fact, not whether the tests are enough.
- **Complexity:** before and after for the measured functions, reported as in section 7. Until then the line says `complexity: not available yet`.
- **`--all`:** lists every fact to look at, then every file by status, every changed symbol and every API change.

A patch on stdin has no sources. Its brief has the same layout from what a patch holds: the files and lines changed, the directories without a changed test, the functions named in the hunk headers with the most changed lines, and the files with the most. It ends with a line saying that symbols, API and complexity need a git range.

### comment

- Renders the `summary` output as a pull request comment and posts it (section 8).
- Takes the same range as `summary`.
- Never runs as part of another command.

## 6. Output

Compact markdown by default. It is written for both people and AI agents: refs first, no decoration, no color when stdout is not a terminal.

Every output starts with a header line:

```text
review 4f2a9c1..working tree (base 4f2a9c1, head 9be03d7 + uncommitted)
```

The header is followed by the sections of the command. `diff` has the skipped-file counts before them, and `summary` has them on its counts line. A change with nothing to report prints the header and `no changes`.

`--json` writes one JSON document per call.

| Field     | Type   | Content                                                                            |
| --------- | ------ | ---------------------------------------------------------------------------------- |
| `schema`  | string | `review/1`                                                                         |
| `command` | string | `diff`, `summary` or `comment`                                                     |
| `range`   | object | `base` and `head` SHAs, and `workingTree` (true when included)                     |
| `skipped` | object | Counts per reason: `lockfile`, `generated`, `vendored`, `binary`, `minified`       |
| `results` | object | Command-specific, below                                                            |

- `diff`: `files`, each with `path`, `oldPath` for a rename, `status`, `symbols` and `hunks`. A symbol has `status`, `kind`, `name`, `container`, `signature`, `exported` and `lines`. Details are open (section 15).
- `summary`: the full fact document: `files`, `totals`, `tests`, `symbols`, `api`, and `lookAt`, the ranked facts of the brief, all of them, not the first 10. A `lookAt` entry has `fact`, `path`, `detail`, and `line` and `symbol` when it has a place. `unavailable` names the facts the call cannot give.
- `comment`: `action` (`created`, `updated`, `unchanged`, `skipped`), `url` when known and `reason` when skipped.

On exit 2, stdout holds `{ "schema", "error": { "code", "message" } }`. The message also goes to stderr as one line. Without `--json`, errors go to stderr only.

## 7. Complexity

Complexity is computed in review. syntax exposes only the node list of a file.

### Roles and modes

A per-language role table maps node kinds to roles: `branch`, `loop`, `case`, `default`, `catch`, `ternary`, `logical`, `else`, `function` and `jump`. A mode is a function over those roles.

| Mode         | Definition                                                                                                                                                  |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cyclomatic` | McCabe: 1, plus one for each branch, loop, non-default case, catch, ternary and each `&&`, `\|\|` and `??`                                                    |
| `nesting`    | Maximum nesting depth of branches and loops inside the function                                                                                             |

- Both modes are always reported.
- Each mode has a threshold with a `warn` and a `max` level: `cyclomatic` warns at 10 with a max of 20, `nesting` warns at 4 with a max of 6.

### Attribution

- A node counts toward the innermost function or method that holds it, by byte range.
- Anonymous functions and closures count toward the enclosing function.
- Functions are matched across the two sides by file (after rename matching), container and name. An unmatched function is added or removed.
- Overloads with the same container and name are matched by order of appearance.

### Unmeasured

A language without a role table reports the function as `unmeasured`. review never reports 0 and never guesses.

### Reporting

- By default review aggregates: one total line with the functions changed and the total increase and decrease.
- Detail follows only for added functions at or over `warn` and for changed functions that cross a threshold level in either direction. Improvements are shown too.
- `--all` lists every changed function.
- Absolute values on unchanged functions are never reported.

```text
complexity (cyclomatic): 6 functions changed, +9 -2
  internal/auth/session.go:42-88 method Store.NewSession  8 -> 14  crossed warn (10)
  internal/auth/token.go:31-38 function parseToken  12 -> 7  below warn (10)
```

## 8. Pull request comment

spine generates the root `action.yml`, which installs the tool. The comment step is a separate composite action in a subdirectory of the repository. It installs review through the root action and runs `review comment`.

```yaml
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
  review:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@<ref>
        with:
          fetch-depth: 0
      - uses: scoutbin/review/comment@<ref>
```

Behaviour:

- One comment per pull request. It is found by a hidden marker in its body and updated in place.
- If the rendered body equals the existing body, the comment is not touched.
- If there is nothing to report and no comment exists, none is created. If one exists, it is updated to say so.
- The body is capped below GitHub's comment size limit. When cut, it ends with a line that says how much was left out.
- The body is also written to the job summary.
- The token is passed through the environment, never as an argument.
- review calls the GitHub API directly. It does not depend on the `gh` CLI.
- A read-only token, as on pull requests from forks, makes review print a notice and exit 0.

Security guidance for the docs:

- Use the `pull_request` event with `permissions: pull-requests: write`.
- Do not use `pull_request_target` with a checkout of the pull request head. That runs untrusted code with a write token.

## 9. Determinism

The same range on the same repository gives byte-identical output on every OS.

- Stable sort everywhere: paths in byte order, symbols in source order.
- No timestamps and no durations.
- Paths are relative to the repository and use `/`.
- No machine-specific data: no absolute paths, user names, host names or locale-dependent formatting.
- Output does not depend on git configuration or user diff drivers (section 4).

## 10. Security and privacy

- **No shell.** git runs with a fixed argument list. Ref input is resolved to SHAs and passed after `--end-of-options`. A ref that starts with `-` cannot become an option.
- **No network** except `review comment`, which calls the GitHub API.
- **Isolated parsing.** Grammars parse untrusted source inside WebAssembly with memory and time limits, as in syntax. A file that crashes or hangs a grammar falls back to plain hunks and is counted.
- **Safe terminal output.** Control characters and escape sequences in file content and paths are escaped in text output.
- **Bounded.** Files over 1 MiB, files with a line over 4 KiB and diffs beyond 5,000 changed files are skipped and counted.
- **Read-only.** review never writes to the repository or changes git state. `review comment` writes only the pull request comment and the job summary.
- **Token handling.** The GitHub token is read from the environment, never accepted as a flag and never printed.

Non-guarantees:

- Repository content is untrusted data. review shows it faithfully, so text written to steer an agent reaches the agent. JSON output keeps file content in dedicated fields.
- review does not detect secrets in changed lines.

## 11. Exit codes and compatibility

| Code | Meaning                                                              |
| ---- | -------------------------------------------------------------------- |
| 0    | Success, the range has changes                                       |
| 1    | Success, the range has no files. Only skipped files still exits 0     |
| 2    | Usage error, or a git or GitHub API failure                          |

- Complexity and thresholds never change the exit code. There is no gating.
- `review comment` exits 0 when it skips posting, such as on a read-only token.
- A file that fails to parse is not an error. It falls back to plain hunks (section 4).
- Failures of git itself, an unresolvable range and an unreadable repository are errors.

Compatibility:

- **JSON:** the `schema` field names the format. New fields and new values are not breaking, and consumers must ignore what they do not know. Removing or renaming a field, or changing its meaning, gets a new schema name.
- **Text output:** made for reading. Its layout may change in a minor release.
- **Flags, commands and exit codes:** removing or changing one is a breaking change after 1.0.

## 12. Non-goals

- No LLM, no scores and no verdicts.
- No type resolution and no call graphs.
- No linting or formatting rules.
- No history beyond the range: no blame, churn or authorship.
- No repository-wide reports of unchanged code.
- No gating.
- No hosts other than GitHub for `comment`.
- No cgo.

## 13. Later

Not commitments:

- More complexity modes, such as `cognitive` (SonarSource rules) and `length`, selected with a flag.
- New dependencies added to manifests such as `go.mod` and `package.json`.
- Configurable thresholds.
- Checks for team principles that linters cannot express.
- Combining with explore to list the callers of changed symbols.

## 14. Acceptance criteria

Range:

- With no argument, the base is the merge base of `HEAD` and the default branch and the head is the working tree. Uncommitted and untracked changes appear in the output, and the header says so.
- `A..B` and `A...B` ignore the working tree. `A...B` uses the merge base of `A` and `B`.
- Every output states the base and head SHAs.
- A ref that starts with `-` is not treated as an option.

Git and parsing:

- A user diff driver, `diff.external`, `textconv` and diff settings in git config do not change the output.
- Renamed files keep their symbols.
- Lockfiles, generated files, vendored paths, binary files and minified files appear only in the skipped counts.
- A file with a syntax error yields the symbols outside the broken region. A file without a grammar falls back to plain hunks.

Determinism:

- Running each command twice on the same range gives byte-identical output.
- The output of a fixture repository is identical on Linux, macOS and Windows.

Complexity:

- Each mode matches hand-computed values on a fixture function per language, including closures, `else if` chains and logical operators.
- A language without a role table reports `unmeasured`, never 0.
- Unchanged functions never appear. A function that crosses a threshold in either direction appears. `--all` lists every changed function.

Commands:

- `summary` reports added, removed and signature-changed exported symbols and whether tests changed, each checked against a fixture change.
- `diff` groups hunks by symbol and shows plain hunks where a file has no symbols.
- `--json` output validates against the published schema for every command, including the error document.

Comment:

- A first run creates one comment. A second run on an unchanged change does not call the update endpoint. A changed body updates the same comment.
- No comment is created when there is nothing to report.
- A body over the size cap is cut below the limit with a note.
- A read-only token prints a notice and exits 0.
- The token never appears in arguments, output or logs.

## 15. Open questions

- JSON schema details, in particular for `diff` and `summary`.
- Whether `diff` has a token budget option, as explore has `--budget`.
