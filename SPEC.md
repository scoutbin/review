# review - product spec

Status: `draft`. Pre-1.0, subject to change.

## 1. Purpose and users

review turns a git change into deterministic facts for a reviewer: an AI agent or a person. It states what changed, how complex it became and what a reader should look at.

review is not a reviewer. It has no LLM, no judgement, no scores and no pass/fail by default.

The scoutbin tools cover the life of a change:

| Tool      | Stage              | Answers                      |
| --------- | ------------------ | ---------------------------- |
| `explore` | during development | Context about a codebase     |
| `review`  | before release     | Facts about a change         |
| `pin`     | any                | System behaviour of commands |
| `digest`  | any                | Facts from logs              |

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
- **Sensitive file:** a file named by what it is, such as a manifest, a workflow or an executable script, which a reviewer reads whatever its content (section 4).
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

The three flags work on `summary` and `diff`. They are mutually exclusive, and a usage error (exit 2) together with a range or `-`. The JSON scope of each call is `branch` (no flag), `uncommitted`, `staged`, `unstaged` or `commits` (`A..B`, `A...B`); a patch on stdin has `source` instead.

- The default branch is the branch `refs/remotes/origin/HEAD` points to. Without it, `main`, then `master`, then `origin/main`, then `origin/master`. If none exists, review exits 2 and asks for an explicit range.
- The working tree includes staged and unstaged changes to tracked files and untracked files that are not ignored.
- `A...B` is the range of a pull request, as GitHub shows it.
- An explicit range compares commits only. The working tree is not read.
- The scope flags read the index and the working tree without writing to them. The staged side is read from the index blobs, and `.gitattributes` for `--staged` from the index.
- In a repository without commits, `--staged` and `--uncommitted` compare against the empty tree.
- Untracked files (not ignored) are in the scopes that include the working tree: no flag, `--uncommitted` and `--unstaged`. Each gets a fact to look at, `untracked, not in git`, as a forgotten `git add` is a common miss.
- Refs are resolved to SHAs once, up front. Everything after that uses the SHAs.
- Output always states what was compared, with SHAs for the sides that are commits. When the working tree or the index is a side, it says so.
- A repository without a merge base (an unrelated history or a shallow clone) is an error that says so and names the explicit range as the way out.
- `-` as the range reads a unified diff from stdin (section 3.1).
- `--root <dir>` sets the repository. Otherwise review walks up from the current directory to the first directory with `.git`.

### 3.1 Patch from stdin

```sh
git diff | review diff
git diff main...HEAD | review summary
```

- With no range argument, no scope flag, no `--root` and stdin that is a pipe or a file, review reads a unified diff from stdin. A scope flag or `--root` names the repository, so a stdin that merely is a pipe, as in many agent harnesses and CI runners, is then not read. `-` as the range does the same explicitly. A terminal on stdin means the default range.
- The input is the diff as `git diff` writes it. A plain `diff -u` patch is accepted too.
- The output depends on the input alone. review does not read the repository, so it works on a patch from anywhere.
- A patch holds only changed lines and some context, not whole files. Of the context, only the line nearest each side of a run is kept, so the output matches that of a git range for the same change. Changes are grouped by the function name git puts in each hunk header, not by parsed symbols. Complexity and API changes are not available, and the output says so.
- What a patch reduces to:
  - Skipped files (section 4) are dropped and counted. They still count as sensitive files when their path or mode says so.
  - `index` lines are dropped, and so are all context lines but the one next to each run. File mode lines are kept as the modes of the file (section 5).
  - Pure renames and mode changes become one line each.
  - A deleted file becomes one line with its removed line count. Its body is not shown.
  - Binary file changes become a count.
- Input over 64 MiB is an error. Empty input means no changes.

## 4. Git and parsing

- git runs with a fixed argument list and never through a shell.
- Refs are passed after `--end-of-options`.
- Hunks come from `git diff --no-ext-diff --no-textconv --histogram -U1 --find-renames`. User diff drivers and git settings cannot change the output.
- The content of both sides is read through one `git cat-file --batch` process. In the default range, the head side is read from the working tree instead. Symlinks are not followed.
- Both sides of every changed file are parsed with syntax.
- A renamed file keeps its symbols: base and head are matched under the old and the new path.
- A file that does not parse, has no symbols or is in a language without a grammar falls back to plain hunks in `diff`. A file with syntax errors is `partial`: symbols outside the broken region are used.

**Skipped files.** These are counted and listed, and their lines are never shown. A skipped file that is a sensitive file (below) still has its sensitive file fact, and its added lines are still scanned for credentials (see Secrets):

- Lockfiles, such as `go.sum`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, `Cargo.lock` and `poetry.lock`.
- Generated files: a line matching `Code generated ... DO NOT EDIT.` added within the first 5 lines of a new file, or replacing such a line in an existing file, or a path with the `linguist-generated` attribute. Adding the marker to existing code does not hide it.
- Vendored paths: a path whose first segment is `vendor` or `node_modules`, or a path with the `linguist-vendored` attribute.
- Binary files.
- Minified files: a name ending in `.min.js`, `.min.mjs`, `.min.cjs`, `.min.css` or `.map`, or a file whose non-blank changed lines are all over 4 KiB. A single long line among other lines does not hide the file, and the line is shown in full.
- Large files, and every file after the first 5,000 in path order.

A file whose new mode is executable (`100755`) or a symlink (`120000`) is never skipped as a lockfile, vendored, generated or minified. Binary and large still apply.

Attributes are read from the base commit, so the change under review cannot mark its own paths. For `unstaged`, whose base side is the index, they are read from `HEAD`. This holds for the attributes that make git treat text as binary too. Without a base commit no attribute applies.

**Sensitive files.** A file is sensitive when its path or mode says what it is. The kinds need only paths and modes, so a patch on stdin gives the same facts as a git range, except the dependency changes below. They are always on, and every file counts, whatever the skip reason and the 5,000 file limit. A file is matched on its new path, and for a rename on its old path too, so a file renamed away from a sensitive path still has the fact. A deleted file is matched on the path it had. Matching is case-insensitive.

review names a kind after what the file is, and does not judge the change. A file has one fact with every kind it matches, in the order of this table:

| Kind         | Matches                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dependency` | At any depth: `go.mod`, `go.sum`, `go.work.sum`, `package.json`, `package-lock.json`, `npm-shrinkwrap.json`, `pnpm-lock.yaml`, `yarn.lock`, `bun.lock`, `bun.lockb`, `requirements*.txt`, `pyproject.toml`, `poetry.lock`, `uv.lock`, `pdm.lock`, `Pipfile`, `Pipfile.lock`, `Cargo.toml`, `Cargo.lock`, `Gemfile`, `Gemfile.lock`, `pom.xml`, `build.gradle`, `build.gradle.kts`, `gradle.lockfile`, `*.csproj`, `packages.lock.json`, `Directory.Packages.props`, `composer.json`, `composer.lock` |
| `ci`         | At any depth: `action.yml`, `action.yaml`, `.gitlab-ci.yml`, `azure-pipelines.yml`, `Jenkinsfile`. From the root: `.github/workflows/`, `.github/actions/`, `.circleci/`, `.buildkite/`                                                                                                                                                                                                                                                                                                              |
| `build`      | At any depth: `Makefile`, `GNUmakefile`, `Dockerfile*`, `*.dockerfile`, `docker-compose*.yml`, `docker-compose*.yaml`, `build.rs`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, `.pypirc`, `pip.conf`, `.cargo/config`, `.cargo/config.toml`, `nuget.config`, `go.work`. From the root: `.goreleaser.yml`, `.goreleaser.yaml`, `install.sh`, `install.ps1`, `setup.py`                                                                                                                                        |
| `governance` | At any depth: `.gitattributes`, `.gitmodules`, `AGENTS.md`, `CLAUDE.md`. From the root: `CODEOWNERS`, `.github/CODEOWNERS`, `docs/CODEOWNERS`, `.github/dependabot.yml`, `.github/dependabot.yaml`, `renovate.json`, `renovate.json5`, `.github/renovate.json`, `.github/renovate.json5`, `SECURITY.md`, `.github/SECURITY.md`, `docs/SECURITY.md`, `.github/copilot-instructions.md`, `.claude/`, `.cursor/rules/`, `LICENSE*`                                                                      |
| `mode`       | A file that became executable or is added executable, or whose mode changed between regular modes                                                                                                                                                                                                                                                                                                                                                                                                    |
| `symlink`    | A symlink added, changed or removed, which is mode `120000` on either side                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `submodule`  | A submodule added, changed or removed, which is mode `160000` on either side                                                                                                                                                                                                                                                                                                                                                                                                                         |

"At any depth" matches the base name, so a manifest under `vendor/` or in a nested package counts, and so does a `Dockerfile` in a subdirectory. A name with a slash, such as `.cargo/config`, matches the end of the path. "From the root" matches the path from the repository root, and a trailing slash takes everything under that directory, so `docs/.github/workflows/ci.yml` and `src/CODEOWNERS` do not match. `*` stops at a slash. A symlink or a submodule has no `mode` kind, only the kind of its type.

**Dependency changes.** For a git range, review reads the base and the head side of a changed manifest and reports what changed inside it, as facts of the manifest's sensitive file. A manifest is read by its base name, matched case-insensitively: `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml` and `requirements*.txt`. Other manifests (`pom.xml`, Gradle, `*.csproj`, `Gemfile`, `composer.json`, `Pipfile`) stay path-only. Lockfiles are read too, as described below. A patch on stdin has no sources, so it has the path fact only. Vendored manifests, which are skipped as vendored, are not read. A manifest renamed in the range is read under its old path for the base side. Nothing is run, and no package manager or network is used.

Each change has a `name`, a `change` (`added`, `removed`, `changed` or `moved`), the `from` and `to` version or spec, a `scope` and, for a dependency that is not read from the default registry, a `source`. A `changed` entry has a different version or spec, or a different source. review does not compare versions, so it says `changed` and never upgraded or downgraded. Entries are paired by scope and name. A removal and an addition of one name in two scopes of the same group are one `moved` change, with `fromScope` and `scope` for where it was and where it is, and `from` and `to` for its versions, equal when only the scope changed. The groups are `require` and `indirect` in `go.mod`, the dependency tables of `package.json` (`dependencies`, `devDependencies`, `peerDependencies`, `optionalDependencies`) and of `Cargo.toml` (`dependencies`, `dev-dependencies`, `build-dependencies`), and in `pyproject.toml` the dependency lists (`dependencies`, `optional-dependencies.*`, `dependency-groups.*`) and the Poetry groups. Any other scope change, such as into `overrides`, is a removal and an addition. A requirements line over 1 KiB is one entry named by its first 64 bytes, with the start of the line and a digest of all of it as its spec. Equal entries cancel, so a reordered file has no changes.

| Manifest         | Entries read, by scope                                                                                                                                                                                                                                                                                                                                                            |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `go.mod`         | `require` and `indirect` (a require with `// indirect`), `replace` (named by the replaced module, with its version when it has one; a target without a version is a `path` source), `exclude` (named by module and version), and the `go` and `toolchain` lines                                                                                                                   |
| `package.json`   | `dependencies`, `devDependencies`, `peerDependencies`, `optionalDependencies`, `bundleDependencies` (and `bundledDependencies`), `overrides`, `resolutions` and `pnpm.overrides` (nested ones named by their path of keys joined with `>`), and `script` for `preinstall`, `install`, `postinstall`, `prepare` and `prepublish`, which run on install. Other scripts are not read |
| `Cargo.toml`     | `dependencies`, `dev-dependencies`, `build-dependencies`, `workspace.dependencies`, `target.<cfg>.<section>`, `patch.<registry>` and `replace`. A dependency renamed with `package` is named by the package. Features are not read                                                                                                                                                |
| `pyproject.toml` | `dependencies`, `optional-dependencies.<extra>`, `dependency-groups.<group>` and `build-system.requires` (PEP 508 strings), `poetry.dependencies`, `poetry.dev-dependencies`, `poetry.group.<group>`, `tool.uv.dev-dependencies` and `tool.uv.sources`                                                                                                                            |
| `requirements*`  | `requirements` (a PEP 508 line), `editable` (`-e`), `include` (`-r` and `-c`), `index` (`--index-url`, `--extra-index-url`, `--find-links`) and `option` (other options). Comments, line continuations and `--hash` options are dropped, so hashes are not compared                                                                                                               |

Python names are normalised as PEP 503 does: lowercase, with each run of `-`, `_` and `.` as one `-`. A Python URL, VCS or path requirement is named by its `#egg=` fragment, else by its own text. The TOML manifests are read by a parser inside review for the subset they use: tables, arrays of tables, dotted and quoted keys, strings, arrays and inline tables. It checks syntax and not the full specification, and bounds the nesting of values.

A `source` is `git` (`git+`, `git@`, `ssh://`, `github:`, `gitlab:`, `bitbucket:`, `gist:`, a `git` key or an `owner/repo` shorthand), `url` (`http://`, `https://` or a `url` key), `path` (`file:`, `link:`, `portal:`, `./`, `../`, `/`, a `path` key, a go.mod `replace` without a version), `alias` (`npm:`), `alt-registry` (a Cargo `registry` key) or `workspace`. A user and password in a URL are replaced by `***`, except the user `git`.

A change is notable when it was not removed and its source is `git`, `url`, `path`, `alias` or `alt-registry`, or its scope is `script`, `replace`, `exclude`, `index`, `overrides`, `resolutions`, `pnpm.overrides` or a Cargo `patch.*`. A `workspace` source, a version change of a registry dependency and the `go` line are not notable.

**Lockfile changes.** A changed lockfile, though skipped for its lines, is read like a manifest. It is read by its base name: `go.sum` and `go.work.sum`, `package-lock.json` and `npm-shrinkwrap.json` (lockfile versions 1, 2 and 3), `pnpm-lock.yaml`, `yarn.lock` (classic and Berry), `Cargo.lock`, `poetry.lock` and `uv.lock`. `bun.lock`, `bun.lockb`, `pdm.lock`, `Pipfile.lock`, `Gemfile.lock` and `composer.lock` stay path-only, and so does every lockfile of a patch on stdin. Nothing is run, and no package manager or network is used.

An entry is a package in the scope `locked`, with its version. In `go.sum` a module version is one entry, and its `/go.mod` hash lines are counted apart, as `N go.mod line(s)`, and are only compared to find a changed hash of the same version. In the other formats a package of the same name in two versions, as `node_modules/a` and `node_modules/x/node_modules/a`, is two entries. Equal entries cancel. The rest are paired by name, first the entries with the same version, then the others in version order. A pair of the same version whose integrity hash or checksum differs is a `changed` entry with `integrityChanged` set, and its `from` and `to` are equal. An entry with a different version or source is `changed` as in a manifest, and the others are `added` or `removed`. Hashes are compared and never shown. A Cargo package without a source is a member of the workspace or a path dependency, and an editable or virtual package of `uv.lock` is a member, with the `workspace` source. Neither is notable.

The `source` follows from where the lockfile resolves the package, and `origin` is the host, or the URL for a `git`, `url` or `path` source, cut at 256 bytes, without its user, password or query. The default registries are `registry.npmjs.org` and `registry.yarnpkg.com` for npm and Yarn, the crates.io index for Cargo, and `pypi.org` and `files.pythonhosted.org` for Python. Another host that serves a package under `/-/` is an `alt-registry`, and any other URL is `url`.

A lockfile change is notable, as a fact of its own listed after its lockfile, when it has the same name and version with another integrity hash or checksum, or when its source is `git`, `url`, `path`, `alias` or `alt-registry`. A move from the default registry to another one counts as an added source and a move back does not. The facts with a changed integrity come first, then the others, and the cap of 5 and the `, N notable not listed` suffix of manifests apply. The text is `locked, integrity changed, same version: 1.2.3 (<origin>)`, or `locked, <source> source <change>: <spec> (<origin>)`.

A lockfile changed with no manifest of its ecosystem changed in its directory is one more fact of the kind `dependency`, `lockfile changed without a manifest change`, ranked with the sensitive files. For the lockfiles of a workspace (`package-lock.json`, `npm-shrinkwrap.json`, `pnpm-lock.yaml`, `yarn.lock`, `bun.lock`, `bun.lockb`, `Cargo.lock`, `uv.lock` and `pdm.lock`) a manifest below the lockfile counts too. A change of mode alone has no such fact. The manifests are `go.mod` for `go.sum`, `go.work` for `go.work.sum`, `package.json` for the npm family, `Cargo.toml`, `pyproject.toml` for Poetry, uv and PDM, `Pipfile`, `Gemfile` and `composer.json`. The fact is given for the path-only lockfiles too.

A lockfile is read up to 32 MiB per side, 50000 packages per side and, for the TOML formats, 8 MiB and 100000 table headers. Only the first 10 changed lockfiles of a change are read. Beyond a limit, or when the file is not valid in its format, the lockfile is not parsed, and its fact ends with `: not parsed: <reason>`, with a reason of `over 32 MiB`, `over 50000 packages`, `invalid or unsupported format`, `unreadable` or `after the first 10 lockfiles`. Parsing time is linear in the size of the file.

A manifest is `not parsed` when a side is not valid JSON, TOML or an object, is over 1 MiB or not a regular file, has more than 2,000 entries, is a symlink or a submodule, or comes after the first 50 manifests of the change. This never fails the run: the manifest keeps its path fact and says `not parsed`.

Each skipped file is listed with its path, its reason and its added and removed line counts, so a reader sees what was left out. A file without read lines, such as a binary file or a large file that was not read, shows no line counts.

**Workflow changes.** For a git range, review reads the base and the head side of a changed GitHub Actions workflow (`.github/workflows/*.yml` and `*.yaml`, directly in that directory) or composite action file (`action.yml` and `action.yaml` anywhere else) and reports what the change introduced or altered, as facts of the file's sensitive file. It compares the two sides and does not look at hunks, so a line that moved or an old finding is not reported. A new file is compared with an empty one, and a deleted file has no findings. A patch on stdin has no sources and gives the path fact only. Vendored files are not read. Nothing is run.

The rules are:

- `trigger`: `pull_request_target` or `workflow_run` is an event of the head and not of the base. The `on` key may be a scalar, a sequence or a map, in block or flow form. Workflows only.
- `permissions`: a scope of the workflow or of a job is `write` or `write-all` in the head where the base did not grant it, or a `permissions` key that restricted the base is removed. A key that is narrowed or kept is not reported. A job without its own key takes the workflow's. Workflows only.
- `uses`: a step or job `uses` is not pinned to a 40-digit hexadecimal commit, and it is new or its ref changed. A local `./` path and a `docker://` image with a `sha256:` digest are pinned. A step that stays as it is, in the same job with the same ref, is not reported. A pinned `uses` that is added or whose commit changes is a finding that is not notable.
- `injection`: an expression `${{ ... }}` in a `run:` or in the `script:` of `actions/github-script` reads an untrusted context that the same job and script kind did not read in the base. The contexts are `github.head_ref` and, under `github.event.`: `issue.title` and `issue.body`; `pull_request.title`, `.body`, `.head.ref`, `.head.label` and `.head.repo.default_branch`; `comment.body`; `review.body`; `review_comment.body`; `discussion.title` and `.body`; `pages.*.page_name`; `commits.*.message`, `.author.email` and `.author.name`; `head_commit.message`, `.author.email` and `.author.name`; `workflow_run.head_branch`, `.head_commit.message`, `.head_commit.author.email`, `.head_commit.author.name`, `.head_repository.description` and `.pull_requests.*.head.ref`. Names are case-insensitive, `['x']` and `.x` are the same, and an index or `*` is the same wildcard. A path that stops before one of them, such as `github.event`, reads it too. A value that goes through `env:` and is used as a shell variable is not an expression in the script and is not reported. Expressions elsewhere than in a script are not reported.
- `secrets`: a job that calls a reusable workflow with `secrets: inherit` where the base did not.

Every finding except a pinned `uses` is notable. A file lists its notable findings as facts of the kind `workflow` at the rank of the sensitive files, right after the file, with `workflow`, `action` or `job <id>` in the symbol column, and at most 5 of a file are listed. A file with more adds `, N notable not listed` to its own fact. The text of the file ends with a colon and `no findings`, `1 finding`, `N findings` or `not parsed: <reason>`. `--all` follows its other sections with one block per file, `workflow: <path>`, that lists every finding as `  <line>  <place>  <detail>` and ends with `+N more, see --json` after 500.

The reader is a bounded subset of YAML written for this and has no dependency. It reads one document, block and flow collections, plain, single and double quoted scalars with the YAML escapes, `|` and `>` block scalars and comments. A file is `not parsed`, with a reason that names the side and the line, when it has anchors, aliases, tags, merge keys, duplicate keys, tabs in indentation, more than one document, a nesting over 64 levels, a value that does not end, a script that is not a scalar or any other construct it does not read. A file over 1 MiB, one that cannot be read and one past the 50 files of a change are `not parsed` too. Reading is linear in the size of the input.

### Secrets

review reports a credential in an added line when it has a well-known prefix and an exact format. It never prints the credential.

Scope:

- Added lines of every file review reads: parsed and unparsed files, and the files skipped for their lines (lockfiles, generated, vendored and minified files). Untracked files of a working-tree scope and the files of a patch on stdin are covered. Binary files are not, and an untracked file over 1 MiB is not read.
- Removed lines and unchanged context are never reported. A credential that was removed is not a finding.
- The detectors are anchored on a prefix or a structure and check length and charset exactly. A match must not follow a letter or digit, and must not be followed by a letter, digit or another character of its charset, so a value that is too long is a near miss. There is no entropy heuristic, no generic `password=` rule and no JWT detector, which is noisy in fixtures.
- A documented placeholder is ignored: an AWS key id that ends in `EXAMPLE`, such as `AKIAIOSFODNN7EXAMPLE`.

Detectors, one table with a name each. `A` is `[A-Za-z0-9]`.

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

The private key header is matched anywhere in a line. When it stands alone on an added line, the lines after it in the same hunk are the key body and are masked, up to a line that has `-----END` and `PRIVATE KEY`. A finding is recorded for the header only. When the header is outside the hunk, the body lines are not recognised.

Redaction:

- A finding has the detector name, the path, the line, a fixed prefix of the credential (the characters up to the end of the detector's literal prefix, for `private-key` the header) and the length. It has no value.
- `review diff` and `review diff --json` replace the matched span of every line they show, added, removed and context, and the hunk headers, with `[redacted <name>]`. Line numbers are unchanged. Text that is derived from the source, such as symbol signatures, import paths, dependency specs and workflow details, is masked the same way.
- Nothing in the output of any command has the credential: not summary, `summary --all`, diff and not their JSON.

Scans are linear in the size of the line: a first byte table picks the detectors, runs are measured once, and no detector backtracks.

## 5. Commands

| Command                  | Question it answers                    | Output                                                                                             |
| ------------------------ | -------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `review diff [range]`    | "What changed, by symbol?"             | A condensed diff grouped by changed symbol. The main input for an AI reviewer                      |
| `review summary [range]` | "Where do I start reviewing?"          | A brief: counts, what to look at first, API changes and whether tests changed. The default command |
| `review comment [range]` | "Put the summary on the pull request." | Renders `summary` as a pull request comment and creates or updates it. GitHub only. Opt-in         |

`review` without a command, and a patch piped to `review`, run `summary`. `diff` is the drill-down for the changed lines.

spine adds `--json`, `--no-color` and `-h`. Every command takes `--root`. `summary` also takes `--all`.

### diff

- Groups changes by file, then by changed symbol in source order.
- A changed line belongs to the innermost symbol that holds it. A symbol holds the comment lines directly above it, a block of lines that start with `//`, `/*`, `*`, `#` followed by a space, or `#` alone, with no blank line between them and the symbol. A decorator that syntax counts in the symbol, as in Python, ends the block above it. A decorator or attribute that syntax leaves out, as in TypeScript or Rust, ends the block too, so a comment above it is outside the symbol. A symbol whose only change is its comment is modified, and shows only those lines. The comment lines do not change the symbol's start line, signature, API facts or complexity. A removed symbol takes its comment lines with it, so its range starts at the comment, and an added symbol shows them.
- A file line (`path (status)`) starts each file. A symbol header follows at the same column, with its status (`added`, `removed`, `modified`), kind, container, name and signature, and for a modified or added function the cyclomatic value when it changed (section 7). Lines carry only their `+` or `-` prefix and the text, and nothing is indented. A line of structure never starts with `+` or `-`, so a line that does is a changed line.
- The file line shows what the mode adds to the status. An added executable (`100755`) is `(added, executable)` and an added symlink (`120000`) is `(added, symlink)`. A file whose mode changed is `(modified, mode 100644 -> 100755)`, or `(mode 100644 -> 100755)` when only the mode changed. A change of type, such as a regular file into a symlink, shows both modes the same way when the patch holds it as one file. git writes it as a deleted and an added file with the same path, and review shows those two. A deleted file shows no mode. `summary --all` adds the same text in parentheses after the path of a file in its status list, as `  run.sh (executable)`.
- A changed line that git marks as the end of its file without a newline is followed by the line `\ No newline at end of file`, as in `git diff`. A change that only adds or removes the final newline shows as the same text on both sides, with the marker on one of them.
- The changed lines are in runs, each led by a hunk line as in `git diff -U1`: `@@ -<old start>[,<count>] +<new start>[,<count>] @@`. The hunk line is computed from the lines shown, not copied from git, so it is right for a symbol that shows only some of the lines of a git hunk. A count of 1 is left out, and a side with no lines shown has no range. A run is the changed lines that stand together in the patch: lines that a symbol took from different places of a git hunk are different runs, each with its own hunk line. So a reader can count lines, and the line numbers are read from the hunk line and counted down. Removed lines are numbered in the base and added lines in the head.
- A run in a modified file is shown with one unchanged line above and one below, each with a leading space, as `git diff -U1` writes them. Two runs whose context lines are the same line or next to each other share one hunk, and the shared line is shown once. The context line is shown even when it lies in another symbol than its run. It is never a changed line: it is not in the counts of added and removed lines, it does not decide the symbol of a line or the generated and long-line skip rules, and it does not enter the API, complexity or brief facts. A context line that ends its file without a newline is followed by the `\ No newline at end of file` marker. An added file is one run with no context, and a deleted file shows no lines.
- A patch from stdin, and a file without symbols, show the hunk lines of the patch, with the function name git gives after `@@` for the first run of a hunk.
- A removed symbol shows its signature and line range, comment included, not its body, so every removed line is either shown or inside a printed range. The `lines` of a removed symbol in the JSON is the same range.
- A deleted file shows its path and line count, not its body.
- An added file shows its lines in one run and no symbols: the lines are all new, and `summary --all` lists its symbols.
- Files that do not parse show plain hunks.
- Lines of a modified symbol that are not changed lines or the context of one are not shown.
- Text spends bytes only on the changed lines, at most two context lines for each run, the hunk lines and one line for each file and symbol. JSON keeps a number on every line.

### summary

The brief is short whatever the size of the change. It holds counts, a ranked list of what to look at, and one line per aggregated fact:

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

- **Counts:** files, and for a range the symbols changed by status. Files deleted as a whole count in one line, `deleted: N files, M lines removed`, and not in the list.
- **Look at:** the facts a reviewer reads first, ranked by kind, then by path, then by line: secrets, then untracked files, then sensitive files, then exported symbols removed, exported symbols whose signature changed, functions at or over `max` complexity, exported symbols added, functions at or over `warn` complexity, then directories with changed code and no changed test, then the unparsed files with the most changed lines, then the largest functions and files, then the complexity facts of test files. Complexity facts rank among the API facts: those at or over `max` after the signature changes and before the added symbols, the others after the added symbols (section 7). The list shows 10 facts and ends with `+N more, use --all` when there are more. Files deleted as a whole add no facts, except sensitive ones. A sensitive file in a range is not listed again as unparsed.
- **Directories without a test:** a directory is a package. A package is tested when a changed test file is in it, or below a test directory whose path from that directory ends the package path, as `test/app/x_test.go` covers `internal/app`. A changed test file that is not deleted also covers a directory it imports, from the imports of its head side: a Go import path equal to the directory or ending in `/` and the directory; a relative TypeScript or JavaScript import (`./`, `../`) resolved against the test file's directory, which covers the directory it names and the directory of the file it names, so `../src` and `../src/index` both cover `src`; a Python dotted import `a.b.c`, which covers a directory ending in `a/b/c` or `a/b`, and a relative one, resolved like a TypeScript import. Other languages are covered by path only, and so is a patch on stdin, which has no sources. A file is a test file by its name or directory pattern for the language (`*_test.go`, `*.test.ts`, `test_*.py`, `tests/`, `src/test/` and similar). Only files with a grammar count as code. A directory with an `example` or `examples` segment is not listed.
- **API changes:** counts of public symbols that were added, removed or changed signature. A symbol is public when syntax reports it exported and none of these hold: the file is Bash; the first segment of its path is `scripts` or `script`; the file is Go and a directory in its path is `internal`; its container names exactly one type-like symbol (class, interface, type, enum or module) of the same file on the same side, and that symbol is not exported. Go methods carry their receiver type as container, with the pointer and type parameters removed. A symbol that becomes or stops being public counts as a change. Two signatures are equal when they match after dropping whitespace that does not separate two word characters and dropping a comma before a closing `)`, `]`, `}` or `>`, so a reflow is not a change. The output shows the signatures as written. The `exported` field of a symbol stays as syntax reports it.
- **Tests:** whether test files changed alongside other files, with the test files deleted as a whole counted apart, as in `tests: 8 test files changed, 53 deleted, alongside 60 other files`. The `, N deleted` part is left out when no test file is deleted. Only test files with a grammar count as test files: a fixture or log in a test directory is in neither count. In JSON, `testFiles` includes the deleted ones and `deleted` says how many they are. review reports the fact, not whether the tests are enough.
- **Secrets:** `secrets: none`, or the count and, per detector, how many, as in `secrets: 3 (2 github-token, 1 slack-token)`. The line is always printed. Each finding is one fact to look at, of the kind `secret`, ranked first: a credential that leaked needs action whatever else the change holds. The place is `path:line`, and the text is `<detector> (<prefix>..., <N> chars)`, with `, in a test file` for a path that is a test file. A file lists at most 5 and adds `, N not listed` to its first fact. `--all` lists every finding in a `secrets:` block, as `  path:line  detail`, up to 500 and then `+N more, see --json`. At most 5,000 findings are kept, and the line adds `, N not counted by detector` for the rest, which are masked all the same.
- **Sensitive:** `sensitive: none`, or the number of sensitive files and, per kind, how many have it, as in `sensitive: 3 files (2 dependency, 1 ci)`. A file with two kinds is in both counts. The line is always printed. Each sensitive file is also one fact to look at, ranked after the untracked files, with a text that gives each kind of the file and then what happened to it: `dependency file, modified`, `ci file, deleted`, `build file, renamed`, `executable, added`, `symlink, added`, `submodule, changed`. A mode change reads `mode 100644 -> 100755`, and with other kinds `build file, mode 100644 -> 100755, modified`. A change of mode alone has no status. For a symlink and a submodule `modified` reads `changed` and `deleted` reads `removed`. Sensitive facts of the same rank are ordered by path, and `--all` lists every one. A sensitive file that is skipped, deleted or past the file limit is listed too. For a manifest read in a range (section 4), the text ends with a colon and the count of its changes, as `dependency file, modified: 2 added, 1 removed, 3 changed, 1 moved`, or `: no dependency changes`, or `: not parsed`, which a lockfile follows with a colon and the reason. A manifest or lockfile that is not supported, and any file of a patch on stdin, has no such part. Its notable changes are each one more fact, of the kind `dependency`, listed right after the sensitive file of their manifest at the same rank, with the dependency in the symbol column: `install script added: node setup.js` for `postinstall`, `dependencies, git source changed: ^1.0.0 -> github:x/a#abc` for `a`, `replace, path source added: ../up` for a module. The text is `<scope>[, <source> source] <change>: <spec>`, or `from -> to` for a change, and `<from scope> -> <scope>` for a move, with specs cut at 60 bytes. At most 5 of a manifest are listed, and a manifest with more adds `, N notable not listed` to its own fact. A 200-package upgrade is one line. `--all` follows its other sections with one block per manifest, `dependencies: <path>`, that lists every change, one per line, as `  <scope>  <name>  <change>`, sorted by scope and name, with `added 1.0`, `removed 1.0`, `1.0 -> 2.0` or `moved 1.0` (`moved 1.0 -> 1.1` when the version changed, with the scope shown as `from -> to`) and, for a source, ` (git source: <origin>)` or, for an integrity change, ` (integrity changed)`. A lockfile has the same block, with `locked` as its scope. A block lists at most 500 changes and ends with `+N more, see --json`.
- **Complexity:** one line for the functions changed, as in section 7. A patch on stdin has no sources and so no complexity.
- **`--all`:** lists every fact to look at, then every file by status, every changed symbol, every API change and every changed function with its complexity before and after.

A patch on stdin has no sources. Its brief has the same layout from what a patch holds: the files and lines changed, the directories without a changed test, the functions named in the hunk headers with the most changed lines, and the files with the most, except a file that already shows through one of those functions. It ends with a line saying that symbols, API and complexity need a git range.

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

The other scopes read `review HEAD..working tree (uncommitted, base 4f2a9c1)`, `review HEAD..index (staged, base 4f2a9c1)` and `review index..working tree (unstaged)`. Without commits, `base 4f2a9c1` reads `no commits yet`.

The header is followed by the sections of the command. `diff` has the skipped-file counts before them, and `summary` has them on its counts line. `diff` and `summary --all` list each skipped file right after the counts, one per line as `  path  reason, +A -R`, with the path escaped. A file without read lines shows only its reason. The default `summary` keeps the counts only. A change with nothing to report prints the header and `no changes`.

`--json` writes one JSON document per call.

| Field          | Type   | Content                                                                                                  |
| -------------- | ------ | -------------------------------------------------------------------------------------------------------- |
| `schema`       | string | `review/1`                                                                                               |
| `command`      | string | `diff`, `summary` or `comment`                                                                           |
| `range`        | object | `scope`, `base` and `head`, and `workingTree` (below)                                                    |
| `skipped`      | object | Counts per reason: `lockfile`, `generated`, `vendored`, `binary`, `minified`, `large`                    |
| `skippedFiles` | array  | One entry per skipped file: `path`, `reason`, `added` and `removed`. Both counts are 0 for a binary file |
| `results`      | object | Command-specific, below                                                                                  |

- `range`: `scope` is `branch`, `uncommitted`, `staged`, `unstaged` or `commits`. `base` and `head` are full SHAs where a side is a commit. For the three local scopes `head` is `HEAD`, the commit the index and the working tree sit on, and `base` is `HEAD` too, except for `unstaged` whose base side is the index and `base` is empty. Both are empty in a repository without commits. `workingTree` is true when the head side is the working tree (`branch`, `uncommitted`, `unstaged`) and false for `commits` and for `staged`, whose head side is the index.
- `diff`: `files`, each with `path`, `oldPath` for a rename, `status`, `oldMode` and `newMode`, `symbols` and `hunks`. `oldMode` and `newMode` are file modes such as `100644`, and each is absent when the patch does not tell it (an added file has no `oldMode`). A line, in `hunks` and in a symbol's `changes`, has `kind`, `line` and `text`, and `noNewline` set to true when it ends its file without a newline, absent otherwise. A context line has `kind` `context` and `context` set to true, absent on a changed line, and its `line` is its number in the head. The context lines of a run are in the same array, before and after its changed lines, and a line shared by two runs appears once. A symbol has `status`, `kind`, `name`, `container`, `signature`, `exported` and `lines`. Details are open (section 15).
- `summary`: the full fact document: `files` (with `path`, `oldPath`, `status`, `oldMode`, `newMode`, `added` and `removed`), `totals`, `tests`, `symbols`, `api`, `complexity` (section 7), `secrets` (each with `path`, `line`, `detector`, `prefix`, `length` and `test`, and no value, with `secretsNotListed` for findings past the limit), `lookAt`, the ranked facts of the brief, all of them, not the first 10, and `sensitive`, one entry per sensitive file with `path`, `oldPath` for a rename, `status` and `kinds`, in path order. A manifest or lockfile that was read has `dependencies`, an array of `{name, change, from, to, scope, source, origin, integrityChanged}` (all changes, sorted by scope and name, empty when none; `from`, `to`, `source`, `origin` and `integrityChanged` are absent when empty or false), and one that was not parsed has `dependenciesNotParsed: true` and, for a lockfile, `notParsedReason`. A lockfile has `lockfile: true`, and `lockfileOnly: true` when no manifest changed with it. All are absent for a patch and for a file that is not supported. A `lookAt` entry has `fact`, `path`, `detail`, and `line` and `symbol` when it has a place. A workflow or composite action file that was read has `workflow`, an array of `{rule, job, step, detail, line, notable}` (empty when none; `job`, `step` and `line` are absent when empty), and one that was not parsed has `workflowNotParsed: true` and `notParsedReason`. A notable finding is a `lookAt` entry with `fact` `workflow`. A sensitive file is a `lookAt` entry with `fact` `sensitive`. `unavailable` names the facts the call cannot give.
- `comment`: `action` (`created`, `updated`, `unchanged`, `skipped`), `url` when known and `reason` when skipped.

On exit 2, stdout holds `{ "schema", "error": { "code", "message" } }`. The message also goes to stderr as one line. Without `--json`, errors go to stderr only.

## 7. Complexity

Complexity is computed in review, from the node list that syntax gives for a file (`Nodes`). It is measured for the functions and methods in the changed symbols, and for them only.

### Roles and modes

A per-language role table maps node kinds to roles: `branch`, `loop`, `case`, `default`, `catch`, `ternary`, `logical`, `else` and `function`. The languages with a table are Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash. A mode is a function over those roles.

- A `branch` is an `if`, and an `elif` or `else if` too. A `loop` is any `for`, `foreach`, `while`, `do`, `until` or `loop`, and a comprehension clause in Python. A `case` is one arm of a `switch`, `match`, `select` or `case`. A `default` arm is the one that matches anything: `default`, a wildcard `_` arm without a guard, or `*` in Bash. A `logical` is `&&`, `||` or `??` (`and` and `or` in Python) between two operands. A `ternary` is the conditional expression. An `else` is the part after `else`: it adds nothing, but it tells an `else if` from an `if`.
- Role tables follow the node kinds of the grammar. A test checks that every kind in every table occurs in the fixtures, so a grammar update that renames a kind fails the tests.

| Mode         | Definition                                                                                                                                     |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `cyclomatic` | McCabe: 1, plus one for each branch, loop, non-default case, catch, ternary and logical operator                                               |
| `nesting`    | The most branches, loops and catches that enclose one another in the function, the innermost included. A function with no branch has nesting 0 |

- Both modes are always reported.
- A chained branch (`elif`, `else if`) has the level of the `if` that opens the chain, so a long chain does not deepen. A ternary, a case arm and a logical operator add to `cyclomatic` and do not nest. A closure does not add a level of its own.
- Each mode has a threshold with a `warn` and a `max` level: `cyclomatic` warns at 10 with a max of 20, `nesting` warns at 4 with a max of 6. A value is at a level when it is equal to or over the threshold.

### Attribution

- A symbol has lines and no byte range, so its function is the outermost function node that lies within the symbol's lines. Lines are the only fact the symbol gives, and the outermost node stays exact when other code shares the line or a decorator comes first.
- A decision node counts toward the innermost function symbol that holds it, by byte range.
- Anonymous functions, closures and lambdas are not symbols and count toward the enclosing function, nesting included. A named function inside a function, and a C# local function, is a symbol of its own: its nodes count toward it and not toward the function around it.
- Functions are matched across the two sides exactly as symbols are (section 5): by kind, container and name, in order of appearance for overloads. An unmatched function is added or removed.
- Each side is parsed once more for its nodes, as `Extract` gives symbols and not nodes. That is done only for a side that holds a changed function and only when its language has a table, so a change to non-code files costs nothing, and a change that only adds or removes functions costs one parse of one side.

### Unmeasured

A function is `unmeasured` when its language has no role table, when no function node was found for the symbol, when a syntax error lies inside it or when the tree could not be read. review never reports 0 and never guesses. A function with an unmeasured side has no value on either side.

### Reporting

- The brief has one aggregate line: `complexity: 6 functions changed, cyclomatic +9 -2, max nesting 5`. It counts the measured functions among the changed symbols. The increase is the cyclomatic complexity of added functions plus the rise of modified ones, the decrease the loss of modified and removed ones, and the max nesting is the deepest function after the change. Unmeasured functions are added to the line (`, 2 unmeasured`), and without any it reads `complexity: no functions changed`.
- Look at holds one fact per changed function, in the cyclomatic or the nesting mode, when after the change it stands at or over `warn` and either crossed a level or grew in that mode (after greater than before). An added function at or over `warn` counts as grown. An unmeasured function gives no fact. A function that fell below a level is shown too, as an improvement, and a drop that stays within a level gives none. A function that qualifies in both modes is one fact with a clause for each. The `fact` name is `complexity`. Each clause reads `<mode> B -> A, <how> <level> (<threshold>)`, where `<how>` is `crossed` when a level was reached, `over` when the function already stood at that level and grew, `below` for a fall (the level it fell under), and an added function reads `<mode> A, added, at or over <level> (<threshold>)`.
- Ranking of complexity facts: a function with a mode at or over `max` ranks after the API facts for removed and changed symbols and before added symbols. Any other complexity fact ranks after the added symbols and before the directories without a test. A complexity fact of a test file, at any level, ranks after every other fact, large files included; it stays in `--all` and in `lookAt`. Within a rank the function with the higher value after the change comes first (the highest value among the modes at the highest level), then by path, then by line.
- `--all` lists every changed function with its values before and after in both modes, `unmeasured` when it has none, and the thresholds.
- `diff` adds `cyclomatic B -> A` to the header of a modified function when the value changed, and `cyclomatic A` to that of an added function when it is over 1.
- JSON `summary` has `complexity` with the `thresholds` and `functions`: for each changed function, `path`, `status`, `kind`, `name`, `container`, `line`, `unmeasured`, and `cyclomatic` and `nesting` with `before` and `after`. A side without the function has no value for it, and an unmeasured function has neither mode.
- Absolute values on unchanged functions are never reported.

```text
look at:
  internal/auth/session.go  method Store.NewSession  cyclomatic 8 -> 14, crossed warn (10)
  internal/auth/token.go    function parseToken      cyclomatic 12 -> 7, below warn (10)
  internal/auth/hash.go     function digest          cyclomatic 12, added, at or over warn (10)
  internal/auth/scan.go     function definitions     cyclomatic 21 -> 30, over max (20)
  internal/auth/query.go    method Query.next        cyclomatic 17 -> 19, over warn (10)
complexity: 6 functions changed, cyclomatic +9 -2, max nesting 5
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
- **Safe terminal output.** Control characters and escape sequences in file content and paths are escaped in text output, and so is every character of the Unicode category Cf (format characters): zero-width spaces and joiners, LRM and RLM, the bidirectional controls, the byte order mark, word joiners and the tag characters. They can make a path, a package name or code read as something else. The escape is `\xNN` below U+0080, `\uNNNN` up to U+FFFF and `\UNNNNNNNN` above it. Paths, symbol names and signatures, changed lines, hunk headers, dependency names, versions and scripts, and error messages all go through it. JSON keeps the characters as they are.
- **Bounded.** A secret scan keeps at most 5,000 findings. Manifests are read up to 1 MiB, 2,000 entries a side and 50 manifests a change, and workflows up to 1 MiB, 2,000 findings and 50 files a change. Files over 1 MiB, files whose changed lines are all over 4 KiB and diffs beyond 5,000 changed files are skipped and counted. Sensitive file facts cover every file.
- **Read-only.** review never writes to the repository or changes git state. `review comment` writes only the pull request comment and the job summary.
- **Token handling.** The GitHub token is read from the environment, never accepted as a flag and never printed.

Non-guarantees:

- Repository content is untrusted data. review shows it faithfully, so text written to steer an agent reaches the agent. JSON output keeps file content in dedicated fields.
- review reports only the credentials of the detectors in section 4, not passwords, high-entropy strings or tokens without a known format. A clean `secrets:` line is not proof that no secret was added. Sensitive file facts come from paths and modes, not from content.

## 11. Exit codes and compatibility

| Code | Meaning                                                           |
| ---- | ----------------------------------------------------------------- |
| 0    | Success, the range has changes                                    |
| 1    | Success, the range has no files. Only skipped files still exits 0 |
| 2    | Usage error, or a git or GitHub API failure                       |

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
- What changed inside the other manifests (`pom.xml`, Gradle, `*.csproj`, `Gemfile`, `composer.json`, `Pipfile`), inside the other lockfiles (`bun.lock`, `pdm.lock`, `Pipfile.lock`, `Gemfile.lock`, `composer.lock`), and workflow files.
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
- Lockfiles, generated files, vendored paths, binary files and minified files appear only in the skipped counts, the skipped file list and, when sensitive, the sensitive file facts. Their lines are never shown.
- Secrets: each detector reports its fixture credential and not its near misses (wrong length, wrong charset, the AWS documentation key), in parsed, unparsed and skipped files, in an untracked file and in a patch on stdin. A removed credential is not reported. The credential is absent from every output, text and JSON.
- Sensitive files of every kind in section 4 give one fact each, from a git range and from the same patch on stdin, whatever their skip reason, including a deleted workflow, a renamed file whose old path was sensitive, a file past the file limit, and a manifest under `vendor/`.
- A file with a syntax error yields the symbols outside the broken region. A file without a grammar falls back to plain hunks.
- The dependency changes of `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml` and requirements files match a fixture change per ecosystem: added, removed, changed and moved entries, indirect requires, replaces, non-registry sources, install scripts and an invalid file that is `not parsed`. A 200-package upgrade is one line of the brief. A patch on stdin gives the path fact only.

Determinism:

- Running each command twice on the same range gives byte-identical output.
- The output of a fixture repository is identical on Linux, macOS and Windows.

Complexity:

- Each mode matches hand-computed values on a fixture function per language, including closures, `else if` chains and logical operators. Every node kind of every role table occurs in the fixtures.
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
