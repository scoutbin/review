---
name: review
description: Gives deterministic facts about a git change: files and symbols changed, API changes, complexity moves and whether tests changed. Use before reviewing or committing a change, or to review a PR range, instead of reading a raw git diff.
license: Apache-2.0
compatibility: Requires the review CLI (brew install scoutbin/tap/review or npm install -g @scoutbin/review) and a git repository.
---

- `review summary <scope>` - the brief: counts, a ranked look-at list, API, tests and complexity. Start here.
- `review diff <scope>` - the changed lines with one context line around each run, grouped by file and symbol. Run it for the files and symbols the brief points at.
- `<scope>` is `--uncommitted` (work in progress), `--staged` (before committing) or `A...B` (a PR, for example `origin/main...HEAD`). `A..B` compares two commits.

Always pass a scope or a range. Bare `review` reads stdin when stdin is a pipe or a file, and in agent harnesses it often is, so the call would read a patch that is not there. A scope flag or `--root <dir>` makes review read the repository.

`git diff | review` also works. A patch has no whole files, so symbols are the function names from hunk headers, and API and complexity are not available. Use a git range for those.

`--all` on `summary` lists every fact, file, symbol and changed function. Add `--json` for structured output. `--comment` writes a pull request comment body for a human to pipe into `gh pr comment`, not for review use, and cannot be combined with `--json`. Exit 1 means no changed files, 2 a usage, git or input error.

review reports facts only. It gives no verdict, does not judge whether tests are enough, and reports complexity only for changed functions. Lockfiles, generated, vendored, binary and minified files are counted and not shown.
