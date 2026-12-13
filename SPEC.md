# review - product spec

Status: `draft`. Pre-1.0, subject to change.

## 1. Purpose and users

review turns a git change into deterministic facts for a reviewer, an AI agent or a person: what changed, how complex it became and what to look at. It is not a reviewer. It has no LLM, no judgement, no scores and no pass/fail.

Job: "Given a change, tell me what it touches and what moved, so I know where to look."

review is built on two shared modules:

- **spine:** CLI framework, releases, installers and the generated install action. It provides the commands `version`, `info`, `check` and `upgrade` and the flags `--json`, `--no-color` and `-h`. review does not reuse those names.
- **syntax:** tree-sitter grammars compiled to WebAssembly, run in a pure Go runtime, no cgo. Languages: Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash.

## 2. Core concepts

- **Range:** the two sides of a change, a base and a head (section 3).
- **Symbol:** a named declaration such as a function, method or type, as syntax defines it: kind, name, signature, container, exported, line range.
- **Changed symbol:** a symbol added, removed or modified between base and head. It is modified when any line of its range, or of the comment above it (section 5), changed.
- **Function:** a function or method. Complexity is measured per function (section 7).
- **Skipped file:** a file review counts but does not read (section 4.2).
- **Sensitive file:** a file named by what it is, such as a manifest, a workflow or an executable script, which a reviewer reads whatever its content (section 4.3).
- **Fact:** a statement derived from the two sides alone. Same input, same fact.

## 3. Range

| Call                         | Base                                        | Head                                                   |
| ---------------------------- | ------------------------------------------- | ------------------------------------------------------ |
| `review <cmd>`               | Merge base of `HEAD` and the default branch | The working tree, uncommitted work included            |
| `review <cmd> A..B`          | Commit `A`                                  | Commit `B`                                             |
| `review <cmd> A...B`         | Merge base of `A` and `B`                   | Commit `B`                                             |
| `review <cmd> --uncommitted` | `HEAD`                                      | The working tree and untracked files (`git diff HEAD`) |
| `review <cmd> --staged`      | `HEAD`                                      | The index (`git diff --staged`)                        |
| `review <cmd> --unstaged`    | The index                                   | The working tree and untracked files (`git diff`)      |

- `A...B` is the range of a pull request as GitHub shows it. An explicit range compares commits only and does not read the working tree.
- The scope flags work on `summary` and `diff`. They are mutually exclusive and a usage error (exit 2) together with a range or `-`.
- The default branch is the branch `refs/remotes/origin/HEAD` points to, else `main`, `master`, `origin/main`, `origin/master` in that order. If none exists, review exits 2 and asks for an explicit range.
- The working tree side holds staged and unstaged changes of tracked files and untracked files that are not ignored. It is in the scopes `branch`, `uncommitted` and `unstaged`. Each untracked file is read as an added file and gets the fact `untracked, not in git`. An untracked symlink is shown as its target and never followed. Only the first 5,000 untracked files are read, each up to 1 MiB, and the rest are `large` and unread.
- Local scopes read the index and the working tree and never write to them. The staged side is read from the index blobs.
- In a repository without commits, `--staged` and `--uncommitted` compare against the empty tree. The default range needs a commit.
- A repository without a merge base (unrelated history, shallow clone) is an error that names fetching the history (`git fetch --unshallow`, or `fetch-depth: 0` in `actions/checkout`) and the explicit range as the ways out. A ref the user names that is not a commit is an error that says to check the name or fetch it (`git fetch origin <name>`). With no default branch the error names `git fetch origin main` and the explicit range.
- Refs are resolved to SHAs once, up front.
- `--root <dir>` sets the repository and must itself contain `.git`, else the error is `repo`. Otherwise review walks up from the current directory to the first directory with `.git`.
- `-` as the range reads a patch from stdin (section 3.1).

The JSON scope of a call is `branch` (no flag), `uncommitted`, `staged`, `unstaged` or `commits` (`A..B`, `A...B`). A patch on stdin has `source` instead (section 6).

### 3.1 Patch from stdin

```sh
git diff | review diff
git diff main...HEAD | review summary
```

- With no range, no scope flag, no `--root` and a stdin that is a pipe or a file, review reads a unified diff from stdin. A scope flag or `--root` names the repository, so a stdin that merely is a pipe, as in agent harnesses and CI runners, is then not read. `-` does the same explicitly, and `--root` with `-` is a usage error. A terminal on stdin means the default range.
- The input is a diff as `git diff` writes it. A plain `diff -u` patch is accepted. Input over 64 MiB, a read failure, or a malformed hunk is an error (JSON code `input`). Text with no diff lines gives no changes, as empty input does.
- The output depends on the patch alone. review does not read the repository.
- A patch holds changed lines and some context, not whole files. Only the context line nearest each side of a run is kept, so the output matches that of a git range for the same change. Changes are grouped by the function name git puts in each hunk header, not by parsed symbols. Symbols, API and complexity are not available, and the output says so.
- Skipped files (section 4.2) are dropped and counted. Pure renames and mode changes are one line each. A deleted file is one line with its removed line count. Binary changes are a count. Sensitive file facts that need only a path or a mode (section 4.3), and credentials (section 4.7), are the same as for a git range. Dependency and workflow changes need sources and are not read.

## 4. Git and parsing

### 4.1 Reading

- git runs as described in section 10. Hunks come from `git diff` with a fixed format (histogram algorithm, one line of context, rename detection, no external diff, no textconv), so user diff drivers and git settings cannot change the output. A git output over 64 MiB is an error that asks for a narrower range.
- Both sides of every changed file are read through one `git cat-file --batch` process. In a scope whose head is the working tree, the head side is read from disk. Symlinks are not followed.
- Both sides are parsed with syntax. A renamed file is matched under its old and new path.
- A file falls back to plain hunks in `diff` when its language has no grammar, a side is over 1 MiB or not a regular file, a side has a line over 4 KiB, or it does not parse. These files are counted as unparsed. A file with syntax errors is still parsed: its symbols are kept, and a function with a syntax error inside is unmeasured.

### 4.2 Skipped files

A skipped file is counted and listed with its path, reason and added and removed line counts, and its lines are never shown. A binary file has no line counts. A file has one reason. Files after the first 5,000 in path order are `large` whatever else applies. For the others it is the first that applies in this order: lockfile name, vendored path, binary, an attribute or size mark (`linguist-vendored`, `linguist-generated`, over 1 MiB, with `linguist-vendored` taking precedence over a size mark), then the content rules (minified, generated). A skipped file that is sensitive keeps its sensitive file fact, and its added lines are still scanned for credentials.

| Reason      | Rule                                                                                                                                                                                                                                                                                |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lockfile`  | Base name (case-sensitive) `go.sum`, `go.work.sum`, `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`, `pnpm-lock.yaml`, `bun.lock`, `bun.lockb`, `Cargo.lock`, `poetry.lock`, `uv.lock`, `Pipfile.lock`, `pdm.lock`, `composer.lock`, `Gemfile.lock` or `packages.lock.json` |
| `vendored`  | First path segment `vendor` or `node_modules`, or the `linguist-vendored` attribute                                                                                                                                                                                                 |
| `binary`    | A binary file                                                                                                                                                                                                                                                                       |
| `large`     | A file over 1 MiB (the working tree file by its size on disk, any other by its object), and every file after the first 5,000 in path order                                                                                                                                          |
| `generated` | The `linguist-generated` attribute, or a line matching `Code generated ... DO NOT EDIT.` (optionally after `//`, `#`, `/*` or `*`) on one of the first 5 lines of a new file or replacing such a line in an existing file. Adding the marker to existing code does not hide it      |
| `minified`  | A name ending in `.min.js`, `.min.mjs`, `.min.cjs`, `.min.css` or `.map`, or a file whose non-blank changed lines are all over 4 KiB. One long line among others does not hide the file, and it is shown in full                                                                    |

A file whose new mode is executable (`100755`) or a symlink (`120000`) is never skipped as lockfile, vendored, generated or minified. Binary and large still apply.

Attributes are read from the base commit, so the change under review cannot mark its own paths. For `--unstaged` they are read from `HEAD`. The same holds for attributes that make git treat text as binary. Without a base commit no attribute applies.

### 4.3 Sensitive files

A file is sensitive when its path or mode says what it is. The kinds need only paths and modes. They are always on and cover every file, whatever its skip reason and the 5,000 file limit. A file is matched on its new path and, for a rename, its old path, and a deleted file on the path it had. Matching is case-insensitive. A file has one fact with every kind it matches, in the order of this table:

| Kind         | Matches                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dependency` | At any depth: `go.mod`, `go.sum`, `go.work.sum`, `package.json`, `package-lock.json`, `npm-shrinkwrap.json`, `pnpm-lock.yaml`, `yarn.lock`, `bun.lock`, `bun.lockb`, `requirements*.txt`, `pyproject.toml`, `poetry.lock`, `uv.lock`, `pdm.lock`, `Pipfile`, `Pipfile.lock`, `Cargo.toml`, `Cargo.lock`, `Gemfile`, `Gemfile.lock`, `pom.xml`, `build.gradle`, `build.gradle.kts`, `gradle.lockfile`, `*.csproj`, `packages.lock.json`, `Directory.Packages.props`, `composer.json`, `composer.lock` |
| `ci`         | At any depth: `action.yml`, `action.yaml`, `.gitlab-ci.yml`, `azure-pipelines.yml`, `Jenkinsfile`. From the root: `.github/workflows/`, `.github/actions/`, `.circleci/`, `.buildkite/`                                                                                                                                                                                                                                                                                                              |
| `build`      | At any depth: `Makefile`, `GNUmakefile`, `Dockerfile*`, `*.dockerfile`, `docker-compose*.yml`, `docker-compose*.yaml`, `build.rs`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, `.pypirc`, `pip.conf`, `.cargo/config`, `.cargo/config.toml`, `nuget.config`, `go.work`. From the root: `.goreleaser.yml`, `.goreleaser.yaml`, `install.sh`, `install.ps1`, `setup.py`                                                                                                                                        |
| `governance` | At any depth: `.gitattributes`, `.gitmodules`, `AGENTS.md`, `CLAUDE.md`. From the root: `CODEOWNERS`, `.github/CODEOWNERS`, `docs/CODEOWNERS`, `.github/dependabot.yml`, `.github/dependabot.yaml`, `renovate.json`, `renovate.json5`, `.github/renovate.json`, `.github/renovate.json5`, `SECURITY.md`, `.github/SECURITY.md`, `docs/SECURITY.md`, `.github/copilot-instructions.md`, `.claude/`, `.cursor/rules/`, `LICENSE*`                                                                      |
| `mode`       | A file added executable, that became executable, or whose mode changed between regular modes                                                                                                                                                                                                                                                                                                                                                                                                         |
| `symlink`    | A symlink added, changed or removed (mode `120000` on either side)                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `submodule`  | A submodule added, changed or removed (mode `160000` on either side)                                                                                                                                                                                                                                                                                                                                                                                                                                 |

"At any depth" matches the base name, so a manifest under `vendor/` or a nested `Dockerfile` counts. A name with a slash, such as `.cargo/config`, matches the end of the path. "From the root" matches from the repository root, and a trailing slash takes everything under that directory, so `docs/.github/workflows/ci.yml` and `src/CODEOWNERS` do not match. `*` stops at a slash. A symlink or submodule has only the kind of its type, not `mode`.

**Fact text.** One clause per kind, then what happened: `dependency file, modified`, `ci file, deleted`, `build file, renamed`, `executable, added`, `symlink, added`, `submodule, changed`. A mode change reads `mode 100644 -> 100755`, with other kinds `build file, mode 100644 -> 100755, modified`, and a change of mode alone has no status. A binary file reads `modified`. For a symlink and a submodule `modified` reads `changed` and `deleted` reads `removed`. A manifest, lockfile or workflow that was read adds `: <summary>` (sections 4.4 to 4.6).

### 4.4 Dependency changes

For a git range, review reads the base and head side of a changed manifest and reports what changed inside it, as facts of the manifest's sensitive file. Nothing is run, and no package manager or network is used. Vendored manifests are not read, and a renamed manifest is read under its old path for the base side.

Manifests are read by base name, case-insensitive: `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml` and `requirements*.txt`. Other manifests (`pom.xml`, Gradle, `*.csproj`, `Gemfile`, `composer.json`, `Pipfile`) are path-only. Lockfiles are read as in section 4.5.

| Manifest         | Entries read, by scope                                                                                                                                                                                                                                                                                                                                                            |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `go.mod`         | `require` and `indirect` (a require with `// indirect`), `replace` (named by the replaced module, with its version when it has one; a target without a version is a `path` source), `exclude` (named by module and version), and the `go` and `toolchain` lines                                                                                                                   |
| `package.json`   | `dependencies`, `devDependencies`, `peerDependencies`, `optionalDependencies`, `bundleDependencies` (and `bundledDependencies`), `overrides`, `resolutions` and `pnpm.overrides` (nested ones named by their path of keys joined with `>`), and `script` for `preinstall`, `install`, `postinstall`, `prepare` and `prepublish`, which run on install. Other scripts are not read |
| `Cargo.toml`     | `dependencies`, `dev-dependencies`, `build-dependencies`, `workspace.dependencies`, `target.<cfg>.<section>`, `patch.<registry>` and `replace`. A dependency renamed with `package` is named by the package. Features are not read                                                                                                                                                |
| `pyproject.toml` | `dependencies`, `optional-dependencies.<extra>`, `dependency-groups.<group>` and `build-system.requires` (PEP 508 strings), `poetry.dependencies`, `poetry.dev-dependencies`, `poetry.group.<group>`, `tool.uv.dev-dependencies` and `tool.uv.sources`                                                                                                                            |
| `requirements*`  | `requirements` (a PEP 508 line), `editable` (`-e`), `include` (`-r` and `-c`), `index` (`--index-url`, `--extra-index-url`, `--find-links`) and `option` (other options). Comments, line continuations and `--hash` options are dropped. A line over 1 KiB is one entry named by its first 64 bytes, with the start of the line and a digest of all of it as its spec             |

Python names are normalised as PEP 503 does. A Python URL, VCS or path requirement is named by its `#egg=` fragment, else by its own text. The TOML manifests are read by a built-in parser for the subset they use (tables, arrays of tables, dotted and quoted keys, strings, arrays, inline tables) that checks syntax only and bounds nesting at 32 levels.

**Entries and changes.** Entries are paired by scope and name, and equal entries cancel, so a reordered file has no changes. A change has:

- `name`, `scope`, and `change`: `added`, `removed`, `changed` or `moved`.
- `from` and `to`: the version or spec before and after. A `changed` entry has a different version, spec or source. review does not compare versions: it says `changed`, never upgraded or downgraded.
- `moved`: one name removed from and added to two scopes of the same group. `fromScope` is where it was, `scope` where it is, and `from` and `to` are its versions, equal when only the scope changed. The groups are `require` and `indirect` in `go.mod`, the dependency tables of `package.json` (`dependencies`, `devDependencies`, `peerDependencies`, `optionalDependencies`) and of `Cargo.toml` (`dependencies`, `dev-dependencies`, `build-dependencies`), and in `pyproject.toml` the dependency lists (`dependencies`, `optional-dependencies.*`, `dependency-groups.*`) and the Poetry groups. Any other scope change, such as into `overrides`, is a removal and an addition.
- `source`, for a dependency not read from the default registry: `git` (`git+`, `git://`, `git@`, `ssh://`, `github:`, `gitlab:`, `bitbucket:`, `gist:`, a `git` key or an `owner/repo` shorthand), `url` (`http://`, `https://` or a `url` key), `path` (`file:`, `link:`, `portal:`, `./`, `../`, `/`, `~/`, a `path` key, a `go.mod` `replace` without a version), `alias` (`npm:`), `alt-registry` (a Cargo `registry` key) or `workspace`. A user and password in a URL are replaced by `***`, except the user `git`.

**Notable changes.** A change is notable when it was not removed and its source is `git`, `url`, `path`, `alias` or `alt-registry`, or its scope is `script`, `replace`, `exclude`, `index`, `overrides`, `resolutions`, `pnpm.overrides` or a Cargo `patch.*`. A `workspace` source, a version change of a registry dependency and the `go` line are not notable.

**Facts.**

- The manifest's fact ends with `: <summary>`: the counts of its changes, as `2 added, 1 removed, 3 changed, 1 moved`, or `no dependency changes`, or `not parsed`. A manifest or lockfile that is not read has no summary.
- Each notable change is one more fact of the kind `dependency`, right after its file at the same rank, with the dependency in the symbol column. The text is `<scope>[, <source> source] <change>: <spec>`, `<from> -> <to>` for a change, `<from scope> -> <scope>` for a move, with specs cut at 60 bytes. A `script` reads `install script added: node setup.js`. Example: `dependencies, git source changed: ^1.0.0 -> github:x/a#abc`.
- At most 5 notable changes of a file are listed. A file with more adds `, N notable not listed` to its own fact. A 200-package upgrade is one line.
- `summary --all` follows its other sections with a block per manifest, `dependencies: <path>`, one line per change, sorted by scope and name: `  <scope>  <name>  <change>`, where change is `added 1.0`, `removed 1.0`, `1.0 -> 2.0`, `moved 1.0` or `moved 1.0 -> 1.1` (scope shown as `from -> to`), cut at 200 bytes, followed by ` (git source: <origin>)` for a source or ` (integrity changed)`. A block lists at most 500 changes and ends with `+N more, see --json`.

**Not parsed.** A manifest is `not parsed` when a side is not valid JSON, TOML or an object, is over 1 MiB or not a regular file, has more than 2,000 entries, is a symlink or submodule, or comes after the first 50 manifests of the change. This never fails the run: the manifest keeps its path fact and says `not parsed`.

### 4.5 Lockfile changes

A changed lockfile, though skipped for its lines, is read like a manifest, by base name: `go.sum` and `go.work.sum`, `package-lock.json` and `npm-shrinkwrap.json` (lockfile versions 1, 2 and 3), `pnpm-lock.yaml`, `yarn.lock` (classic and Berry), `Cargo.lock`, `poetry.lock` and `uv.lock`. `bun.lock`, `bun.lockb`, `pdm.lock`, `Pipfile.lock`, `Gemfile.lock` and `composer.lock` are path-only, and so is every lockfile of a patch on stdin.

- An entry is a package with scope `locked` and its version. A package in two versions, as `node_modules/a` and `node_modules/x/node_modules/a`, is two entries. In `go.sum` a module version is one entry, and its `/go.mod` hash lines are counted apart (scope `go.mod`, shown as `N go.mod line(s)`) and only compared to find a changed hash of the same version.
- Equal entries cancel. The rest are paired by name, first those with the same version, then the others in version order. A pair of the same version whose integrity hash or checksum differs is `changed` with `integrityChanged` set and equal `from` and `to`. Other pairs are `changed`, `added` or `removed` as in a manifest. Hashes are compared and never shown.
- A Cargo package without a source, and an editable or virtual `uv.lock` package, is a workspace member with the `workspace` source and is not notable.
- `source` follows from where the lockfile resolves the package, and `origin` is the host, or the URL for a `git`, `url` or `path` source, cut at 256 bytes, without user, password or query. The default registries are `registry.npmjs.org` and `registry.yarnpkg.com` (npm, Yarn), the crates.io index (Cargo), and `pypi.org` and `files.pythonhosted.org` (Python). Another host serving a package under `/-/` is an `alt-registry`, and any other URL is `url`.
- A lockfile change is notable when it has the same name and version with another integrity hash or checksum, or its source is `git`, `url`, `path`, `alias` or `alt-registry`. A move from the default registry to another counts as an added source and a move back does not. Notable facts follow the file as in section 4.4, those with a changed integrity first, with the same cap of 5 and `--all` block (scope `locked`). The text is `locked, integrity changed, same version: 1.2.3 (<origin>)` or `locked, <source> source <change>: <spec> (<origin>)`.
- A lockfile changed with no manifest of its ecosystem changed in its directory adds a fact of the kind `dependency`, `lockfile changed without a manifest change`, ranked with the sensitive files, and sets `lockfileOnly`. For the lockfiles of a workspace (`package-lock.json`, `npm-shrinkwrap.json`, `pnpm-lock.yaml`, `yarn.lock`, `bun.lock`, `bun.lockb`, `Cargo.lock`, `uv.lock`, `pdm.lock`) a manifest below the lockfile counts too. A change of mode alone has no such fact. The manifests are `go.mod` for `go.sum`, `go.work` for `go.work.sum`, `package.json` for the npm family, `Cargo.toml`, `pyproject.toml` for Poetry, uv and PDM, `Pipfile`, `Gemfile` and `composer.json`. Path-only lockfiles get this fact too.
- Limits: 32 MiB and 50,000 packages per side, for the TOML formats 8 MiB and 100,000 table headers, and the first 10 changed lockfiles of a change. Beyond a limit, or for a file that is invalid in its format, the lockfile is not parsed and its fact ends with `: not parsed: <reason>`, with reason `over 32 MiB` (`over 8 MiB` for the TOML formats), `over 50000 packages`, `invalid or unsupported format`, `unreadable`, `symlink or submodule` or `after the first 10 lockfiles`.

### 4.6 Workflow changes

For a git range, review reads the base and head side of a changed GitHub Actions workflow (`.github/workflows/*.yml` and `*.yaml`, directly in that directory) or composite action file (`action.yml` and `action.yaml` elsewhere) and reports what the change introduced or altered, as facts of the file's sensitive file. It compares the two sides, not hunks, so a line that moved or an old finding is not reported. A new file is compared with an empty one. A deleted file, a mode-only change and a vendored file are not read. A patch on stdin gives the path fact only. Nothing is run.

| Rule          | Reported when                                                                                                                                                                                                                                                                                                    |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `trigger`     | `pull_request_target` or `workflow_run` is an event of the head and not of the base. `on` may be a scalar, sequence or map, in block or flow form. Workflows only                                                                                                                                                |
| `permissions` | A scope of the workflow or a job is `write` or `write-all` in the head where the base did not grant it, or a `permissions` key that restricted the base is removed. Narrowed or kept keys are not reported. A job without its own key takes the workflow's. Workflows only                                       |
| `uses`        | A step or job `uses` is new or its ref changed, and it is not pinned to a 40-digit hexadecimal commit. A local `./` path and a `docker://` image with a `sha256:` digest are pinned. A pinned `uses` that is added or whose commit changes is also a finding, but not notable. An unchanged step is not reported |
| `injection`   | An expression `${{ ... }}` in a `run:` or in the `script:` of `actions/github-script` reads an untrusted context that the same job and script kind did not read in the base. Only expressions in scripts count: a value that goes through `env:` and is used as a shell variable is not reported                 |
| `secrets`     | A job calls a reusable workflow with `secrets: inherit` where the base did not                                                                                                                                                                                                                                   |

The untrusted contexts are `github.head_ref` and, under `github.event.`: `issue.title` and `issue.body`; `pull_request.title`, `.body`, `.head.ref`, `.head.label` and `.head.repo.default_branch`; `comment.body`; `review.body`; `review_comment.body`; `discussion.title` and `.body`; `pages.*.page_name`; `commits.*.message`, `.author.email` and `.author.name`; `head_commit.message`, `.author.email` and `.author.name`; `workflow_run.head_branch`, `.head_commit.message`, `.head_commit.author.email`, `.head_commit.author.name`, `.head_repository.description` and `.pull_requests.*.head.ref`. Names are case-insensitive, `['x']` and `.x` are the same, and an index or `*` is the same wildcard. A path that stops before one of them, such as `github.event`, reads it too.

**Facts.** Every finding except a pinned `uses` is notable. The file's fact ends with `: no findings`, `: 1 finding`, `: N findings` (notable ones) or `: not parsed: <reason>`. Each notable finding is one more fact of the kind `workflow` at the rank of sensitive files, right after the file, with `workflow`, `action` or `job <id>` in the symbol column, in line order. At most 5 of a file are listed, and a file with more adds `, N notable not listed` to its own fact. `summary --all` follows its other sections with a block per file, `workflow: <path>`, listing every finding as `  <line>  <place>  <detail>` and ending with `+N more, see --json` after 500.

**Parsing.** The reader is a bounded YAML subset with no dependency: one document, block and flow collections, plain, single and double quoted scalars with YAML escapes, `|` and `>` block scalars, comments. A file is `not parsed`, with a reason naming the side and line, when it has anchors, aliases, tags, merge keys, duplicate keys, tabs in indentation, more than one document, block nesting over 64 or flow nesting over 32, a value that does not end, a script that is not a scalar, or any other construct it does not read. A file over 1 MiB, unreadable, a symlink or submodule, with more than 2,000 findings, or past the first 50 files of a change is `not parsed` too. Reading is linear in the size of the input.

### 4.7 Secrets

review reports a credential in an added line when it has a well-known prefix and an exact format. It never prints the credential.

- **Scope:** added lines of every file review reads, including unparsed files, files skipped for their lines (lockfiles, generated, vendored, minified), untracked files and the files of a patch on stdin. Binary files, and an untracked file over 1 MiB, are not read. Removed lines and context are never reported.
- **Matching:** detectors are anchored on a prefix or a structure and check length and charset exactly. A match must not follow a letter or digit and must not be followed by a letter, digit or another character of its charset, so a value that is too long is a near miss. There is no entropy heuristic, no generic `password=` rule and no JWT detector. An AWS key id ending in `EXAMPLE`, such as `AKIAIOSFODNN7EXAMPLE`, is ignored. Scans are linear in the line length.

`A` is `[A-Za-z0-9]`.

| Name                        | Pattern                                                                                                                                   |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `aws-access-key-id`         | `AKIA` or `ASIA`, then `[A-Z2-7]{16}`                                                                                                     |
| `github-token`              | `gh` and one of `p o u s r`, `_`, then `A{36}`                                                                                            |
| `github-fine-grained-token` | `github_pat_`, then `[A-Za-z0-9_]{82}`                                                                                                    |
| `gitlab-token`              | `glpat-`, then `[A-Za-z0-9_-]{20}`                                                                                                        |
| `slack-token`               | `xoxb-`, `xoxp-`, `xoxa-` or `xoxr-`, then `[A-Za-z0-9-]{40,100}`                                                                         |
| `slack-app-token`           | `xapp-1-`, `A{9,12}`, `-`, `[0-9]{10,13}`, `-`, `[a-z0-9]{64}`                                                                            |
| `stripe-live-key`           | `sk_live_` or `rk_live_`, then `A{24,99}`                                                                                                 |
| `google-api-key`            | `AIza`, then `[A-Za-z0-9_-]{35}`                                                                                                          |
| `anthropic-api-key`         | `sk-ant-`, then `[A-Za-z0-9_-]{80,120}`                                                                                                   |
| `openai-api-key`            | `sk-`, then `[A-Za-z0-9_-]{40,200}` that contains `T3BlbkFJ`                                                                              |
| `npm-token`                 | `npm_`, then `A{36}`                                                                                                                      |
| `pypi-token`                | `pypi-AgEIcHlwaS5vcmc`, then `[A-Za-z0-9_-]{50,300}`                                                                                      |
| `twilio-api-key`            | `SK`, then `[a-f0-9]{32}`                                                                                                                 |
| `sendgrid-api-key`          | `SG.`, `[A-Za-z0-9_-]{22}`, `.`, `[A-Za-z0-9_-]{43}`                                                                                      |
| `shopify-token`             | `shpat_`, `shpca_`, `shppa_` or `shpss_`, then `[a-f0-9]{32}`                                                                             |
| `azure-storage-key`         | `AccountKey=`, then `[A-Za-z0-9+/]{86}==`                                                                                                 |
| `digitalocean-token`        | `dop_v1_`, then `[a-f0-9]{64}`                                                                                                            |
| `private-key`               | `-----BEGIN `, an optional `RSA `, `DSA `, `EC `, `OPENSSH `, `ENCRYPTED ` or `PGP `, then `PRIVATE KEY-----` or `PRIVATE KEY BLOCK-----` |

The private key header is matched anywhere in a line, and its match runs to the end of a `-----END ...-----` on the same line, else to the end of the line. When the header stands alone on a line, the following lines of the same hunk, up to but not including a line with `-----END` and `PRIVATE KEY`, are masked as the key body. Only the header is a finding. A header outside the hunk does not mask the body.

**Redaction.** A finding has the detector name, the path, the line, a fixed prefix of the credential (the detector's literal prefix, `-----BEGIN ` for `private-key`) and its length (none for `private-key`). It has no value. The matched span of every line `diff` shows, added, removed and context, and of hunk headers, is replaced by `[redacted <name>]` with line numbers unchanged, in text and JSON. Text derived from source (symbol signatures, import paths, dependency names, versions and origins, workflow details) is masked the same way. No command's output, `summary` and `summary --all` included, holds a credential.

## 5. Commands

| Command                  | Question it answers           | Output                                                                                                    |
| ------------------------ | ----------------------------- | --------------------------------------------------------------------------------------------------------- |
| `review diff [range]`    | "What changed, by symbol?"    | A condensed diff grouped by changed symbol. The main input for an AI reviewer                             |
| `review summary [range]` | "Where do I start reviewing?" | A brief: counts, what to look at first, API changes, tests. The default command, and for a patch on stdin |

`review` without a command runs `summary`. Both commands take `--root`, the scope flags (section 3) and `--json`. `summary` also takes `--all`.

### diff

- Output is grouped by file, then by changed symbol in source order. A removed symbol is placed where the next surviving symbol of the base stands.
- A changed line belongs to the innermost symbol that holds it. Changed lines outside every symbol are shown first, as plain hunks.
- A symbol holds the comment lines directly above it: a block of lines starting with `//`, `/*`, `*` (followed by a space, `/` or nothing), `#` (followed by a space, `#` or nothing) with no blank line between. A decorator or attribute that syntax leaves out of the symbol (TypeScript, Rust) ends the block. One that syntax counts in the symbol (Python) starts it, so a comment above a Python decorator belongs to the symbol. A symbol whose only change is its comment is modified and shows only those lines. The comment does not change the symbol's start line, signature, API facts or complexity. A removed symbol's range starts at its comment, and an added symbol shows it.
- A file line `path (status)` starts each file, with `old -> new` for a rename. The mode adds to it: `(added, executable)`, `(added, symlink)`, `(modified, mode 100644 -> 100755)` or `(mode 100644 -> 100755)` when only the mode changed. A change of type, such as a regular file into a symlink, shows both modes when the patch holds it as one file. git writes it as a deleted and an added file with the same path, and review shows those two. A deleted file shows no mode.
- A symbol header follows at the same column: status (`added`, `removed`, `modified`), kind, container, name and signature, then for a removed symbol `lines <start>-<end>`, and for a modified or added function the cyclomatic value when it changed: `cyclomatic B -> A`, or `cyclomatic A` for an added function over 1 (section 7).
- A removed symbol shows its header and line range, comment included, not its body. A deleted file shows `path (deleted, N lines)`. An added file shows its lines as one run and no symbols (`summary --all` lists its symbols). A file without symbols, a file that does not parse and a patch on stdin show plain hunks.
- Changed lines are in runs, each led by a hunk line `@@ -<old start>[,<count>] +<new start>[,<count>] @@` computed from the lines shown, with a count of 1 left out and no range for a side with no lines. The first run of a git hunk adds git's function name after `@@`. A run is changed lines that stand together in the patch, so lines a symbol took from different places of one git hunk are different runs. Removed lines are numbered in the base and added lines in the head, and a reader counts down from the hunk line.
- A run in a modified file has one unchanged line above and below, with a leading space. Runs whose context lines are the same or adjacent share one hunk, and the shared line is shown once. A context line is shown even when it lies in another symbol, and it is never a changed line: it is not in any count, does not decide the symbol of a line or the skip rules, and does not enter API, complexity or brief facts.
- A line at the end of its file without a newline is followed by `\ No newline at end of file`, as in `git diff`. Adding or removing only the final newline shows the same text on both sides with the marker on one.
- A run that is formatting only as a whole (see Formatting only lines under summary) is shown as one line `formatting only, N lines (old S-E, new S-E)` in place of its hunk line, its lines and its context lines, with a side that has no lines left out: `formatting only, N lines (new S-E)`. `N` is the number of changed lines of the run and `S-E` the first and last line number of each side. A run that is only partly formatting is shown in full.
- Lines carry only their `+`, `-` or space prefix and the text, with nothing indented, and a line of structure never starts with `+` or `-`. Lines of a modified symbol that are neither changed nor context are not shown.

### summary

The brief is short whatever the size of the change.

```text
review <header>
14 files, 23 symbols changed (5 added, 2 removed, 16 modified), skipped: 1 lockfile
look at:
  go.mod                    dependency file, modified
  internal/auth/session.go  method Store.NewSession  exported signature changed
  internal/api/handler.go   function Delete          exported, removed
  internal/auth/            code changed, no test changed
api: 2 added, 1 removed, 1 signature changed
tests: 3 test files changed alongside 11 other files
sensitive: 1 file (1 dependency)
secrets: none
complexity: 6 functions changed, cyclomatic +9 -2, max nesting 5
next: review diff for the changed lines
```

- **Counts:** `N files, M symbols changed (A added, R removed, X modified)` for a range, `N files, +A -R` for a patch, with `, skipped: <counts>` when files were skipped. Files deleted as a whole add the line `deleted: N files, M lines removed` and no facts, except sensitive ones.
- **Look at:** the ranked facts below, 10 of them, ending with `+N more, use --all` when there are more, or `look at: nothing flagged`. A sensitive file in a range is not listed again as unparsed. The path column and the symbol column are padded to their longest cell of at most 40 bytes, so a longer cell is written in full, followed by two spaces, and does not widen the column for the other rows. When any row has a symbol, a row without one gets an empty symbol cell, so the details start in one column. A patch's `large-function` symbol is git's function name without its trailing `{`, `:` and spaces, in text and in JSON, which carry the same fact.
- **`next:`** the last line, naming the call that shows the same change with `diff`: `next: review diff for the changed lines`, with `--uncommitted`, `--staged` or `--unstaged` after `diff` for that scope, with the range as given (`review diff A...B for the changed lines`), and `next: pipe the same patch into review diff` for a patch on stdin. `--root` is not repeated. The comment body has no such line.
- **`api:`** (range only) `api: A added, R removed, S signature changed` or `api: no changes`.
- **`tests:`** `tests: 3 test files changed alongside 11 other files`, with `, N deleted` after `changed` when test files were deleted as a whole (`tests: 8 test files changed, 53 deleted, alongside 60 other files`), `tests: only test files changed (N test files)` or `tests: no test file changed (N other files)`. Only test files with a grammar count: a fixture in a test directory is in neither count. review reports the fact, not whether the tests are enough.
- **`sensitive:`** `sensitive: none` or `sensitive: 3 files (2 dependency, 1 ci)`, a file with two kinds counted in both.
- **`secrets:`** `secrets: none` or `secrets: 3 (2 github-token, 1 slack-token)` in detector table order, with `, N not counted by detector` for findings past the limit below.
- **`complexity:`** (range only) section 7.
- **`unparsed:`** (range only, when any) `unparsed: N files, shown as plain hunks in diff`.
- **Patch on stdin:** the same layout without `api:` and `complexity:`, ending with `note: symbols, API and complexity need a git range` before `next:`.
- **`--all`:** lists every fact to look at and, after the counts and the other lines, every file by status (`modified`, `added`, `deleted`, `renamed`, `mode`) as `  path[ (mode note)] +A -R`, the skipped files after the counts line, the secrets, a `symbols: N changed (added X, modified Y, removed Z; <kind> n)` block with every changed symbol, an `api changes: N` block with every API change (with `(was <old signature>)`), every changed function with its complexity (section 7), then the dependency and workflow blocks (sections 4.4 to 4.6), and ends with the `next:` line.

**Ranking.** Facts are ordered by rank, then in a rank by size (larger first) where one applies, then path, then line.

| Rank | `fact`                                | Fact                                                                                                                                                              |
| ---- | ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | `secret`                              | A credential (below)                                                                                                                                              |
| 2    | `untracked`                           | An untracked file                                                                                                                                                 |
| 3    | `sensitive`, `dependency`, `workflow` | A sensitive file, then its notable dependency changes and findings (sections 4.3 to 4.6), by path. Deleted, skipped and past-the-limit sensitive files are listed |
| 4    | `api-removed`                         | An exported symbol removed                                                                                                                                        |
| 5    | `api-changed`                         | An exported symbol whose signature changed                                                                                                                        |
| 6    | `complexity`                          | A function with a mode at or over `max` (section 7)                                                                                                               |
| 7    | `api-added`                           | An exported symbol added                                                                                                                                          |
| 8    | `complexity`                          | Any other complexity fact, by the highest value after the change                                                                                                  |
| 9    | `untested`                            | A directory with changed code and no changed test                                                                                                                 |
| 10   | `unparsed`                            | A range only: an unparsed file with changed lines, formatting only ones left out, most first                                                                      |
| 11   | `large-function`                      | A patch only: the 5 functions named in hunk headers with the most changed lines                                                                                   |
| 12   | `large-file`                          | A patch only: the 5 files with the most changed lines, formatting only ones left out, except one already shown through a function                                 |
| 13   | `complexity`                          | The complexity facts of test files, at any level                                                                                                                  |

**Formatting only lines.** The size of an `unparsed` or `large-file` fact is its changed lines minus the lines that only change formatting, and a file left with none has no such fact. Its detail reads `N lines changed (M formatting only), not parsed` for `unparsed` and `N lines changed (M formatting only)` for `large-file`, and without the parentheses when M is zero. A run is the changed lines of a hunk with no unchanged line between them. A line is compared by its key: its whitespace separated fields joined by one space, so whitespace inside a line is never removed (`rm -rf /tmp/x` and `rm -rf / tmp/x` differ). In a file where indentation has a meaning (`.py`, `.pyi`, `.yml`, `.yaml`, `.mk` and `Makefile`, any case) the leading whitespace stays in the key as it is, so a change of indentation counts there. In a Markdown file (`.md`, `.markdown`, `.mdx`) a table separator row, one of only `|`, `:`, `-` and spaces with at least one `|` and one `-`, has each run of `-` read as one and the space around its cells dropped, so `| --- | --- |`, `|------|------|` and `|---|---|` are equal and alignment colons still count. A run is formatting only as a whole when it has only blank lines, or when the keys of its removed lines joined by a space equal the keys of its added lines joined by a space, which covers lines that were rewrapped. The diff collapses such a run only in a Markdown file or when its keys are equal line by line, since outside Markdown a line break can change meaning (`echo rm -rf /` split into `echo` and `rm -rf /`). Else the removed and added lines of the run with equal keys cancel one to one, and each pair is formatting only. A line at the end of its file without a newline never equals one with it. The keys are read before credentials are masked, so a changed credential is never formatting only. The `large-function` size, the counts of added and removed lines, the totals, and the secret, sensitive file, dependency and workflow facts do not change.

A patch has no `untracked`, `api-*`, `complexity` or `unparsed` facts. Files deleted as a whole add no facts, except sensitive ones.

**Secret facts.** Each finding is one fact at `path:line` with the text `<detector> (<prefix>..., <N> chars)`, without the length for `private-key`, and `, in a test file` for a test file path. A file lists at most 5 and adds `, N not listed` to its first fact. `--all` lists every finding in a `secrets:` block as `  path:line  detail`, up to 500, then `+N more, see --json`. At most 5,000 findings are kept. The rest are masked all the same and counted in `secretsNotListed`.

**Directories without a test.** A directory is a package. Only files with a grammar count as code, and directories with an `example` or `examples` segment are not listed. A directory is tested when:

- a changed test file that is not deleted is in it; or
- a changed test file that is not deleted lies below a test directory (`src/test`, `test`, `tests`, `__tests__`, `spec`, `specs`) whose parent is the repository root or a leading part of the directory's path and whose remaining path ends the directory's path, as `test/app/x_test.go` covers `internal/app`; or
- a changed test file that is not deleted imports it, read from the head side: a Go import path equal to the directory or ending in `/` and the directory; a relative TypeScript or JavaScript import (`./`, `../`) resolved against the test file's directory, covering the directory it names and the directory of the file it names (`../src` and `../src/index` both cover `src`); a Python dotted import `a.b.c`, covering a directory ending in `a/b/c` or `a/b`, or a relative one, resolved like a TypeScript import. Other languages are covered by path only, and so is a patch on stdin.

A file is a test file by base name (`*_test.go`, `*.test.*`, `*.spec.*`, `test_*.py`, `*_test.py`, `*_test.*`, `*_test`, `test_*`, `*Test.*`, `*Test`, `*Tests.*`, `*Tests`) or by a directory segment `test`, `tests`, `__tests__`, `spec`, `specs` or the pair `src/test`.

**API changes.** Counts of public symbols added, removed or changed in signature. The counts include the symbols of files deleted as a whole, which give no facts to look at. A symbol is public when syntax reports it exported and none of these hold: the file is Bash or a test file; the first path segment is `scripts` or `script`; the file is Go and a directory in its path is `internal`; its container names exactly one type-like symbol (class, interface, type, enum, module) in the same file and side, and that symbol is not exported. Go methods carry their receiver type as container, without pointer and type parameters. A symbol that becomes or stops being public counts as a change. Two signatures are equal when they match after dropping whitespace that does not separate two word characters and a comma before a closing `)`, `]`, `}` or `>`, so a reflow is not a change. The output shows signatures as written, and the `exported` field stays as syntax reports it. The fact text is `exported, removed`, `exported, added` or `exported signature changed`.

## 6. Output

Compact text by default, for people and AI agents: refs first, no decoration, no color. Every output starts with a header:

```text
review 4f2a9c1..working tree (base 4f2a9c1, head 9be03d7 + uncommitted)
```

The other headers are `review HEAD..working tree (uncommitted, base 4f2a9c1)`, `review HEAD..index (staged, base 4f2a9c1)`, `review index..working tree (unstaged)`, `review <base>..<head>` for commits and `review patch from stdin`. SHAs are 7 characters, and without commits `base 4f2a9c1` reads `no commits yet`.

After the header, `diff` prints `skipped: <counts>` (or `skipped: none`) followed by the skipped files, and `summary --all` lists them after its counts line, one per line as `  path  reason, +A -R`. A file without read lines shows only its reason. The default `summary` has the counts only. A change with no files and nothing skipped prints the header and `no changes`. With only skipped files, `diff` prints `no reviewable files` and `summary` does too unless sensitive files or credentials exist, which it still reports.

### JSON

`--json` writes one document per call, which validates against `schema/review-1.schema.json`. Optional fields are absent, not null or empty, unless stated.

| Field          | Type   | Content                                                                                   |
| -------------- | ------ | ----------------------------------------------------------------------------------------- |
| `schema`       | string | `review/1`                                                                                |
| `command`      | string | `diff` or `summary`                                                                       |
| `range`        | object | `scope`, `base`, `head` and `workingTree`, or `source: "stdin"` for a patch               |
| `skipped`      | object | Counts per reason: `lockfile`, `generated`, `vendored`, `binary`, `minified`, `large`     |
| `skippedFiles` | array  | One entry per skipped file: `path`, `reason`, `added` and `removed` (0 for a binary file) |
| `results`      | object | Per command, below                                                                        |

`range`: `scope` is `branch`, `uncommitted`, `staged`, `unstaged` or `commits`. `base` and `head` are full SHAs where a side is a commit. For the local scopes `head` is `HEAD`, the commit the index and working tree sit on, and `base` is `HEAD` too, except for `unstaged`, whose base is the index and `base` is empty. Both are empty without commits. `workingTree` is true when the head side is the working tree (`branch`, `uncommitted`, `unstaged`) and false for `commits` and `staged`.

**`diff` results:** `files`, each with:

| Field                | Content                                                                                                                                                                                                                                  |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `path`, `oldPath`    | The new path, and the old one for a rename                                                                                                                                                                                               |
| `status`             | `added`, `deleted`, `modified`, `renamed` or `mode`                                                                                                                                                                                      |
| `oldMode`, `newMode` | File modes such as `100644`, each absent when the patch does not tell it (an added file has no `oldMode`)                                                                                                                                |
| `removed`            | The line count of a deleted file, whose body is not shown                                                                                                                                                                                |
| `parsed`             | Whether changes are grouped by symbol. `hunks` then holds the changed lines outside every symbol                                                                                                                                         |
| `symbols`            | Each with `status` (`added`, `removed`, `modified`), `kind`, `name`, `container`, `signature`, `exported`, `lines` (`start`, `end`, in the head, or the base for a removed symbol) and `changes`, its lines (empty for a removed symbol) |
| `hunks`              | Each with `oldStart`, `newStart`, `context` (git's function name) and `lines`                                                                                                                                                            |

A line has `kind` (`added`, `removed`, `context` or `formatting`), `line`, `text`, `noNewline` (true when it ends its file without a newline) and, on a context line, `context: true`. `line` is the number in the base for a removed line and in the head otherwise. The context lines of a run are in the same array around its changed lines, and a line shared by two runs appears once. A run that is formatting only as a whole is one entry of kind `formatting` in place of its lines and its context lines, with an empty `text`, `count` (its changed lines), `old` and `new` (`start` and `end` of each side, absent for a side with no lines) and `line`, the first line of `new`, or of `old` when `new` is absent.

**`summary` results:**

| Field              | Content                                                                                                                                                                                                                                                                                                                     |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `files`            | Each with `path`, `oldPath`, `status`, `oldMode`, `newMode`, `added` and `removed`                                                                                                                                                                                                                                          |
| `totals`           | `files`, `added`, `removed`                                                                                                                                                                                                                                                                                                 |
| `tests`            | `testFiles` (deleted included), `otherFiles`, `alongside` (boolean) and `deleted` (optional)                                                                                                                                                                                                                                |
| `lookAt`           | The ranked facts, all of them: `fact` (`secret`, `untracked`, `sensitive`, `dependency`, `workflow`, `api-removed`, `api-changed`, `api-added`, `complexity`, `untested`, `unparsed`, `large-function`, `large-file`), `path` (a file, or a directory ending in `/`), `detail`, and `line` and `symbol` when it has a place |
| `secrets`          | Each with `path`, `line`, `detector`, `prefix`, `length` (absent for `private-key`) and `test` (true for a test file path), in path and line order, never a value                                                                                                                                                           |
| `secretsNotListed` | Credentials past the limit that are masked and not listed                                                                                                                                                                                                                                                                   |
| `sensitive`        | One entry per sensitive file, in path order: `path`, `oldPath`, `status` (as for files, plus `binary`), `kinds` (in the order of the kinds table) and the fields below                                                                                                                                                      |
| `symbols`          | A range only: `added`, `removed`, `modified`, `kinds` (count per kind), `unparsed` (files shown as plain hunks) and `changed`, each with `path`, `status`, `kind`, `name`, `container`, `signature`, `exported` and `line`                                                                                                  |
| `api`              | A range only: each with `path`, `status` (`added`, `removed`, `changed`), `kind`, `name`, `container`, `signature`, `oldSignature` (for `changed`) and `line`                                                                                                                                                               |
| `complexity`       | A range only: `thresholds` and `functions` (section 7)                                                                                                                                                                                                                                                                      |
| `unavailable`      | The facts the call cannot give: `symbols`, `complexity`, `api` for a patch, empty for a range                                                                                                                                                                                                                               |

Fields of a `sensitive` entry that was read:

- `dependencies`: an array of `{name, change, scope, from, to, fromScope, source, origin, integrityChanged}` (section 4.4), sorted by scope, name and change, empty when nothing changed. `from`, `to`, `fromScope`, `source`, `origin` and `integrityChanged` are absent when empty or false. `origin` and `integrityChanged` are for lockfiles. `source` is one of `git`, `url`, `path`, `alias`, `alt-registry`, `workspace`.
- `dependenciesNotParsed: true`, for a manifest or lockfile that was supported and not parsed, with `notParsedReason` for a lockfile.
- `lockfile: true` for a lockfile of a range, and `lockfileOnly: true` when no manifest changed with it.
- `workflow`: an array of `{rule, job, step, detail, line, notable}` (section 4.6), in line order, empty when none. `rule` is `trigger`, `permissions`, `uses`, `injection` or `secrets`. `job` is absent for the workflow itself and for the steps of an action file, `step` is the step id or name, else `#` and its number, and `line` is the line in the head and absent for permissions removed from the workflow.
- `workflowNotParsed: true` with `notParsedReason` (`over 1 MiB`, `unreadable`, `symlink or submodule`, `after the first 50 workflows`, `over 2000 findings`, or `base` or `head` with the line and reason).

All of these are absent for a patch and for a file that is not supported.

**Errors.** On exit 2 the message goes to stderr as `error: <message>`, and with `--json` stdout holds `{ "schema", "error": { "code", "message" } }`. `code` is `usage` (bad flags, a range that is not a range, scope flag misuse), `input` (a patch on stdin that cannot be read or is invalid), `repo` (not a repository), `range` (a ref that is not a commit, no default branch, no merge base), `git` (git failed) or `internal`.

## 7. Complexity

Complexity is measured for the functions among the changed symbols, and for them only, from the syntax tree of each side.

### Roles and modes

A per-language table maps node kinds to roles. Languages with a table: Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash.

- `branch`: an `if`, an `elif` or `else if`, and in Python the `if` clause of a comprehension. `loop`: `for`, `foreach`, `while`, `do`, `until` or `loop`, and in Python a comprehension `for` clause. `case`: one arm of a `switch`, `match`, `select` or `case`. The default arm (`default`, a `_` arm without a guard, `*` in Bash) is not counted. `catch`: a catch or except clause. `logical`: `&&` or `||` (all languages but Python), `??` (also in TypeScript, JavaScript, C#), `and` or `or` in Python, between two operands. `ternary`: the conditional expression, which Go and Rust do not have.

| Mode         | Definition                                                                                                                                     |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `cyclomatic` | McCabe: 1, plus one for each branch, loop, non-default case, catch, ternary and logical operator                                               |
| `nesting`    | The most branches, loops and catches that enclose one another in the function, the innermost included. A function with no branch has nesting 0 |

- Both modes are always reported. A chained branch (`elif`, `else if`) has the level of the `if` that opens the chain, so a long chain does not deepen. A ternary, a case arm and a logical operator add to `cyclomatic` and do not nest.
- Thresholds: `cyclomatic` warns at 10 with a max of 20, `nesting` warns at 4 with a max of 6. A value is at a level when equal to or over the threshold.

### Attribution

- A symbol has lines and no byte range, so its function is the outermost function node within the symbol's lines. This stays exact when other code shares a line or a decorator comes first.
- A decision node counts toward the innermost function symbol that holds it. Anonymous functions, closures and lambdas are not symbols and count toward the enclosing function, nesting included. A named function inside a function, and a C# local function, is a symbol of its own.
- Functions are matched across the two sides as symbols are (section 5): by kind, container and name, in order of appearance for overloads. An unmatched function is added or removed.

### Unmeasured

A function is `unmeasured` when its language has no table, no function node was found for the symbol, a syntax error lies inside it, or the tree could not be read. review never reports 0 and never guesses. A function with an unmeasured side has no value on either side.

### Reporting

- **Brief line:** `complexity: 6 functions changed, cyclomatic +9 -2, max nesting 5`. It counts the measured functions among the changed symbols. The increase is the cyclomatic complexity of added functions plus the rise of modified ones, the decrease the loss of modified and removed ones, and max nesting is the deepest function after the change. Unmeasured functions add `, 2 unmeasured`. With none changed it reads `complexity: no functions changed`.
- **Facts:** one fact per changed function, kind `complexity`, when after the change it stands at or over `warn` in a mode and either crossed a level or grew in that mode (an added function counts as grown). A function that fell below a level is shown too, as an improvement. A drop within a level, and an unmeasured function, give no fact. A function that qualifies in both modes is one fact with a clause for each, joined by `; `. A clause reads `<mode> B -> A, crossed <level> (<threshold>)` when a level was reached, `<mode> B -> A, over <level> (<threshold>)` when it already stood at that level and grew, `<mode> B -> A, below <level> (<threshold>)` for a fall (the level it fell under), and `<mode> A, added, at or over <level> (<threshold>)` for an added function.
- **Ranking:** in section 5. Within a rank the function with the higher value after the change comes first (the highest value among the modes at the highest level). Absolute values of unchanged functions are never reported.
- **`diff`:** the function header shows `cyclomatic B -> A` or `cyclomatic A` (section 5).
- **`--all`:** a block `complexity: N functions changed (cyclomatic warn 10, max 20, nesting warn 4, max 6)` and, per changed function, `  <status> <kind> <path>:<line> <name>  cyclomatic B -> A, nesting B -> A` with `(added)`, `(removed)` or `unmeasured`.
- **JSON:** `complexity` has `thresholds` (`cyclomatic` and `nesting`, each with `warn` and `max`) and `functions`, each with `path`, `status`, `kind`, `name`, `container`, `line`, `unmeasured`, and `cyclomatic` and `nesting` as `{before, after}`. A side without the function has no value, and an unmeasured function has neither mode.

```text
look at:
  internal/auth/session.go  method Store.NewSession  cyclomatic 8 -> 14, crossed warn (10)
  internal/auth/token.go    function parseToken      cyclomatic 12 -> 7, below warn (10)
  internal/auth/hash.go     function digest          cyclomatic 12, added, at or over warn (10)
  internal/auth/scan.go     function definitions     cyclomatic 21 -> 30, over max (20)
  internal/auth/query.go    method Query.next        cyclomatic 17 -> 19, over warn (10)
```

## 8. Pull request comment

`review summary --comment` (and bare `review`, which runs summary) writes the brief as the body of a pull request comment. review only renders. It never posts, never reads a token and never uses the network or `gh`. The user pipes the body into `gh`.

- `--comment` exists on `summary` only. `diff --comment` is a usage error (exit 2, code `usage`). `--comment` with `--json` is a usage error (exit 2, code `usage`).
- Range, scope flags, `--all`, `--root` and a patch on stdin work as for `summary`, with the same facts, counts and vocabulary.
- Stdout is the body and nothing else: the line `<!-- scoutbin/review -->`, then plain markdown. The marker lets a workflow find its own comment.
- The header is `**review** `<range>`: <counts>`. Counts that are zero are left out of the parentheses, and `, skipped: ...` is there only when files were skipped.
- `#### Look at` lists the facts in rank order as bullets. A dependency or workflow finding that follows its sensitive file is a sub-bullet of that file, without the place word (`workflow`, `action`) and with `job `name`:` kept. The first 10 facts are visible, filled with whole items: a file is never split from its findings. The rest are in a `<details>` block headed `N more to look at`. `--all` shows every fact and has no block. With no facts the section says `nothing flagged`.
- `#### Counts` has one line for each count that is not zero: `API`, `Sensitive`, `Secrets`, `Tests`, `Complexity` and `Unparsed`. `Tests` always stays. A missing line means zero. Secrets stay masked: the detector, the prefix and the length. A patch on stdin has no `API`, `Complexity` or `Unparsed` line and ends with a `Note` line.
- Every value that comes from the change (paths, symbol names, job names, versions, reasons) is an inline code span, so it cannot render as a link, an image, HTML or a mention. The fence is one backtick longer than the longest run in the value, with a space on both sides when the value starts or ends with a backtick or is all spaces. An empty value is `(empty)`. Control characters are escaped first (section 10). Wording written by review is plain text.
- `--pr-url <url>` links each file to its place in the pull request and is valid only with `--comment`. It must be `https://<host>/<owner>/<repo>/pull/<number>`: a plain host (GitHub Enterprise included, no port or user), owner and repo of `A-Za-z0-9._-`, digits, and no query, fragment or trailing slash. Anything else is a usage error (exit 2, code `usage`). Without it paths are code spans with no link.
- A file links to `<url>/files#diff-<sha256 of the path, lowercase hex>`. `R<line>` is added when the line of the fact is an added line of the patch. A fact of the old side (a removed API or a deleted file) uses the hash of the old path and `L<line>` when that line is a removed line. A directory is a code span with no link.
- The body is at most 60,000 bytes, below GitHub's limit of 65,536 characters. When cut, whole items are removed from the end of the facts and a paragraph says how many facts: `and N more, not shown (60,000 byte limit)`.
- Exit codes are those of `summary`. With no changed files the body is the marker and the header line, and the exit code is 1.

```markdown
<!-- scoutbin/review -->

**review** `782505c..ec1af4a`: 16 files, 53 symbols changed (52 added, 1 modified)

#### Look at

- [`.github/workflows/greet.yml`](https://github.com/o/r/pull/7/files#diff-1f0c...) ci file, added: 2 findings
  - trigger added: `workflow_run`
  - job `greet`: untrusted input in run: `github.event.workflow_run.head_commit.message`
- [`internal/quota/quota.go`](https://github.com/o/r/pull/7/files#diff-9a4e...R12) function `Allow` cyclomatic 14, added, at or over warn (10)

<details><summary>11 more to look at</summary>

- `internal/quota/` code changed, no test changed

</details>

#### Counts

- Sensitive: 1 file (1 ci)
- Tests: 3 test files changed alongside 13 other files
- Complexity: 23 functions changed, cyclomatic +115, max nesting 5
```

Post or update the comment as the local user with `gh`:

```sh
review summary --comment main...HEAD | gh pr comment 123 --edit-last --create-if-none --body-file -
```

`--edit-last` edits the last comment of the current user, so it replaces any earlier comment of that user, not only the brief.

In GitHub Actions, the composite action `comment/action.yml` posts the comment as `github-actions[bot]`. review stays free of the network and of tokens: the action runs `review summary --comment` and calls `gh`, and the token reaches `gh` only.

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

- The action does not install review. If `review` is not on PATH it fails.
- Only `pull_request` is supported. Any other event, `pull_request_target` included, fails: it gives a write token to a workflow next to untrusted code.
- The range is `<base sha>...<head sha>` of the pull request, so the checkout needs both (`fetch-depth: 0`).
- Inputs: `all` (default `false`), `token` (default `github.token`) and `author` (default `github-actions[bot]`). Outputs: `comment-id` and `action`, one of `created`, `updated`, `unchanged`, `skipped`.
- Exit 0 and 1 of review both post. Exit 2 fails the step.
- The existing comment is the first one whose author is `author` and whose first line is the marker. The marker alone never matches. A different body is sent with PATCH, an equal body is left alone, no match is created with POST. The body is read from a file by `gh`, never interpolated into a command.
- The body is always appended to the job summary.
- On a pull request from a fork the token is read-only. The action prints a notice, makes no API call and leaves the brief in the job summary.

Pin actions to a commit and pass event data through `env`, never as `${{ }}` inside `run:`.

## 9. Determinism

The same range on the same repository gives byte-identical output on every OS: paths in byte order and relative to the repository with `/`, symbols in source order, no timestamps, durations, absolute paths, user or host names, and no locale-dependent formatting. Output does not depend on git configuration or diff drivers (section 10).

## 10. Security and privacy

- **No shell.** git runs with a fixed argument list. Refs are resolved to SHAs and passed after `--end-of-options`, so a ref starting with `-` is never an option. Environment variables and settings that redirect git or change its output (external diff, pager, config, index and object locations) are removed or pinned, git takes no optional locks and never fetches objects.
- **No network** (nothing in review uses it today).
- **Isolated parsing.** Grammars parse untrusted source inside WebAssembly with memory and time limits. A file that crashes or hangs a grammar falls back to plain hunks. Compiled grammars are cached in a per-user directory that must be private to the user. Otherwise the cache is ignored with a warning on stderr.
- **Safe terminal output.** In text output, control characters, C1 controls, U+2028 and U+2029, every Unicode format character (category Cf: zero-width spaces and joiners, LRM and RLM, bidirectional controls, byte order mark, word joiners, tag characters) and bytes that are not UTF-8 are escaped, as `\r`, `\n`, `\xNN` (below U+0080 and for invalid bytes), `\uNNNN` (up to U+FFFF) or `\UNNNNNNNN`. Tab is kept. This covers paths, symbol names and signatures, changed lines, hunk headers, dependency names, versions and scripts, workflow details and error messages. JSON keeps the characters as they are.
- **Bounded.**

| Input                      | Limit                                                                                     |
| -------------------------- | ----------------------------------------------------------------------------------------- |
| Patch on stdin, git output | 64 MiB                                                                                    |
| Files read                 | 5,000 per change, 1 MiB each, no changed line over 4 KiB (otherwise skipped, section 4.2) |
| Secret findings            | 5,000 (the rest are masked and counted)                                                   |
| Manifests                  | 1 MiB, 2,000 entries a side, 50 per change                                                |
| Lockfiles                  | 32 MiB (TOML 8 MiB), 50,000 packages a side, 10 per change                                |
| Workflows and action files | 1 MiB, 2,000 findings, 50 per change                                                      |

Sensitive file facts cover every file.

- **Read-only.** review never writes to the repository or changes git state.

Non-guarantees:

- Repository content is untrusted data. review shows it faithfully, so text written to steer an agent reaches the agent. JSON keeps file content in dedicated fields.
- review reports only the credentials of the detectors in section 4.7, not passwords, high-entropy strings or tokens without a known format. A clean `secrets:` line is not proof that no secret was added. Sensitive file facts come from paths and modes, not content.

## 11. Exit codes and compatibility

| Code | Meaning                                                                                                                |
| ---- | ---------------------------------------------------------------------------------------------------------------------- |
| 0    | Success, the range has changes. A range with only skipped files exits 0                                                |
| 1    | Success, the range has no files and nothing skipped                                                                    |
| 2    | Usage error, an unreadable patch, a git failure (an unresolvable range, an unreadable repository) or an internal error |

Complexity and thresholds never change the exit code. There is no gating. A file that fails to parse is not an error (section 4.1).

Compatibility:

- **JSON:** the `schema` field names the format. New fields and new values are not breaking, and consumers must ignore what they do not know. Removing or renaming a field, or changing its meaning, gets a new schema name.
- **Text output:** made for reading. Its layout may change in a minor release.
- **Flags, commands and exit codes:** removing or changing one is a breaking change after 1.0.

## 12. Non-goals

No LLM, scores or verdicts. No type resolution or call graphs. No linting or formatting rules. No history beyond the range: no blame, churn or authorship. No repository-wide reports of unchanged code. No gating. No cgo.

## 13. Later

Not commitments:

- More complexity modes, such as `cognitive` (SonarSource rules) and `length`, selected with a flag.
- What changed inside the other manifests (`pom.xml`, Gradle, `*.csproj`, `Gemfile`, `composer.json`, `Pipfile`) and the other lockfiles (`bun.lock`, `pdm.lock`, `Pipfile.lock`, `Gemfile.lock`, `composer.lock`).
- Configurable thresholds.
- Checks for team principles that linters cannot express.
- Combining with explore to list the callers of changed symbols.
- The pull request comment (section 8), with GitHub as the only host.

## 14. Acceptance criteria

Each is checked against fixtures, and the output is identical on Linux, macOS and Windows.

- **Range:** no argument compares the merge base with the working tree, untracked files included, and the header says so. `A..B` and `A...B` ignore the working tree. Every output states its sides, with SHAs for commits. A ref starting with `-` is not an option.
- **Git:** user diff drivers, `diff.external`, `textconv` and diff settings in git config do not change the output. Renamed files keep their symbols. Skipped files appear only in the counts, the skipped list and, when sensitive, the sensitive file facts.
- **Parsing:** a file with a syntax error yields the symbols outside the broken region. A file without a grammar falls back to plain hunks.
- **Secrets:** each detector reports its fixture credential and not its near misses (wrong length, wrong charset, the AWS documentation key), in parsed, unparsed and skipped files, untracked files and a patch on stdin. A removed credential is not reported. The credential is absent from every output.
- **Sensitive files:** each kind gives one fact from a git range and from the same patch on stdin, whatever the skip reason, including a deleted workflow, a rename away from a sensitive path, a file past the file limit and a manifest under `vendor/`.
- **Dependencies, lockfiles, workflows:** fixture changes per ecosystem and per rule give the added, removed, changed, moved, notable and `not parsed` outcomes of section 4. A 200-package upgrade is one line of the brief. A patch on stdin gives the path fact only.
- **Complexity:** each mode matches hand-computed values on a fixture function per language, including closures, `else if` chains and logical operators. A language without a table reports `unmeasured`, never 0. Unchanged functions never appear, a function that crosses a threshold in either direction does, and `--all` lists every changed function.
- **Commands:** `summary` reports added, removed and signature-changed exported symbols and whether tests changed. `diff` groups hunks by symbol and shows plain hunks where a file has no symbols. Two runs on one range are byte-identical. `--json` validates against the published schema for every command, including the error document.

## 15. Open questions

- Whether `diff` has a token budget option, as explore has `--budget`.
- Whether the `api:` counts should leave out files deleted as a whole, as the facts to look at do.
