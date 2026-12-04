# Benchmark: review and a raw git diff

An AI reviewer that reads a raw `git diff` pays for context lines, headers, lockfiles, binary notices and the body of every deleted file. This report measures how much of that review removes, and checks with counts that it does not drop changed lines. It compares `review diff` and `review summary`, each on a commit range and on a patch piped from git, with `git diff` and `git diff -U0`.

The numbers were taken at review commit `af6aa1e` (HEAD, built from `git archive`, not the working tree). `review summary` is about to become a short reviewer brief and the default command. The tables will be re-run once the brief lands, and the summary rows here describe the facts output of this commit.

## Setup

| | |
| --- | --- |
| Commit | `af6aa1e`, built with `CGO_ENABLED=0 go build` from `git archive HEAD` |
| Machine | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.4, git 2.54.0 |
| Corpus | 10 fixed ranges `A...B` in 5 local repositories, pinned by full SHA in the script (table below) |
| Method | Five runs per command. The tables show the median wall time. Tokens are ceil(bytes / 4), the rule the other scoutbin tools budget with. |
| Script | [scripts/bench/compare.py](scripts/bench/compare.py) |

Re-run: `go build` review from the commit to measure, then `python3 -I scripts/bench/compare.py <review-binary> [<code-root>]`. The code root holds `scoutbin/{explore,pin,syntax,digest,spine}` and `i4n` (default `~/code`). The repositories are only read, and `HOME` is redirected so no personal git or review setting applies. The run takes about 90 seconds.

The machine was not idle: the load average was 6 to 9 with an editor and a security scanner running. Treat absolute times as an upper bound.

## Method

- **Baselines.** `git diff A...B` (3 lines of context) and `git diff -U0 A...B`, the fairer one, since review also drops context.
- **Review outputs.** `review diff A...B`, `review summary A...B`, and the pipe forms `git diff A...B | review diff` and `| review summary`. The pipe forms time review alone, fed the patch git printed. The git time is in the baseline rows. The pipe form reads no repository, so it runs outside one.
- **Percentages.** Change in tokens against a baseline. Negative means review is smaller.
- **Quality** is a set of deterministic counts, with no model judging. It measures:
  - *Retention:* the share of added lines in non-skipped files of the raw patch that appear, by path, line number and text, in the text of `review diff`. The range form is compared with `git diff --histogram -U0 --find-renames`, the flags review uses itself. The pipe form is compared with the default `git diff` it was fed. Removed lines are classified as shown, collapsed or lost.
  - *Collapsed:* removed lines not shown because their file was deleted (`path (deleted, N lines)`) or their symbol was removed (`removed ... lines S-E`, matched on the old line range). The script checks that the line count of each deleted file matches the raw patch.
  - *Attribution:* of the changed lines review shows, how many sit under a named symbol, how many are outside any symbol in a parsed file, and how many are in a file without symbols (documentation, JSON, YAML). From `review diff --json`.
  - *Noise:* the bytes of the default `git diff`, split by what they hold, as tokens. Skipped files count whole (headers and content) under their reason. Headers are `diff --git`, `index`, mode, rename and `---`/`+++` lines of the kept files. Hunk headers (`@@`) and changed lines are "kept". The columns round per column, so a row can differ from its total by a token.
- **What quality does not measure.** Whether a reviewer finds more or fewer bugs with the output. Whether the symbol grouping is correct. Whether a line sits under the right symbol, only that it is shown at the right path and line. Whether the summary facts (complexity, API changes) are right. Removed lines in the pipe form are not classified. The corpus is the work of one author, mostly Go with one TypeScript repository, so the skipped reasons are lockfile, binary and generated only; no vendored file occurs.

## Corpus

| Range | Repository | Shape | Commits | Files | Skipped | Added | Removed |
| --- | --- | --- | --- | --: | --: | --: | --: |
| small fix | scoutbin/explore | Go, one line | `98548e4...d7b6b28` | 1 | 0 | 1 | 1 |
| feature with tests | scoutbin/explore | Go, new file, spec and tests | `edf836b...a0ac12f` | 7 | 0 | 221 | 7 |
| feature series | scoutbin/explore | Go, three commits | `81f5263...7aff854` | 13 | 0 | 806 | 103 |
| refactor | scoutbin/pin | Go, shared code moved between engines | `adc2424...507183a` | 3 | 0 | 36 | 48 |
| large deletion | scoutbin/explore | Go, 90 files deleted, binary and lockfile | `509d36a...26bc4a8` | 131 | 10 | 61 | 8,900 |
| large move in | scoutbin/syntax | Go, 106 files added, binary | `4743014...91324a0` | 106 | 10 | 8,989 | 2 |
| multi-language import | scoutbin/digest | Go, Java, C#, Python, Node, lockfiles | `55057e5...a8d6b10` | 256 | 9 | 20,088 | 5 |
| dependency upgrade | i4n | TypeScript, lockfile | `b408f70...f91f787` | 22 | 1 | 1,141 | 4,541 |
| feature | i4n | TypeScript | `f91f787...0d6c7a5` | 22 | 1 | 784 | 909 |
| workflows and lockfile | scoutbin/spine | YAML, JSON, Go, pnpm lockfile | `601985a...80e5dac` | 11 | 1 | 286 | 13 |

## Output size and time

| Command | Bytes | Lines | Tokens | Median ms |
| --- | --: | --: | --: | --: |
| **small fix** |  |  |  |  |
| `git diff` | 681 | 13 | 171 | 17 |
| `git diff -U0` | 415 | 7 | 104 | 16 |
| `review diff` | 351 | 6 | 88 | 257 |
| `review summary` | 341 | 10 | 86 | 248 |
| `git diff \| review diff` | 339 | 6 | 85 | 13 |
| `git diff \| review summary` | 195 | 7 | 49 | 11 |
| **feature with tests** |  |  |  |  |
| `git diff` | 22,252 | 370 | 5,563 | 20 |
| `git diff -U0` | 14,010 | 275 | 3,503 | 19 |
| `review diff` | 15,971 | 279 | 3,993 | 265 |
| `review summary` | 2,857 | 42 | 715 | 253 |
| `git diff \| review diff` | 14,151 | 253 | 3,538 | 12 |
| `git diff \| review summary` | 418 | 14 | 105 | 11 |
| **feature series** |  |  |  |  |
| `git diff` | 44,591 | 1,281 | 11,148 | 17 |
| `git diff -U0` | 37,874 | 1,027 | 9,469 | 17 |
| `review diff` | 43,079 | 996 | 10,770 | 265 |
| `review summary` | 8,001 | 126 | 2,001 | 313 |
| `git diff \| review diff` | 39,360 | 962 | 9,840 | 12 |
| `git diff \| review summary` | 614 | 20 | 154 | 12 |
| **refactor** |  |  |  |  |
| `git diff` | 2,933 | 112 | 734 | 18 |
| `git diff -U0` | 2,531 | 100 | 633 | 16 |
| `review diff` | 1,870 | 54 | 468 | 331 |
| `review summary` | 893 | 17 | 224 | 264 |
| `git diff \| review diff` | 2,598 | 92 | 650 | 11 |
| `git diff \| review summary` | 276 | 10 | 69 | 10 |
| **large deletion** |  |  |  |  |
| `git diff` | 305,194 | 9,964 | 76,299 | 32 |
| `git diff -U0` | 298,303 | 9,732 | 74,576 | 29 |
| `review diff` | 13,050 | 304 | 3,263 | 873 |
| `review summary` | 25,640 | 389 | 6,410 | 920 |
| `git diff \| review diff` | 12,503 | 270 | 3,126 | 15 |
| `git diff \| review summary` | 4,883 | 128 | 1,221 | 15 |
| **large move in** |  |  |  |  |
| `git diff` | 290,280 | 9,616 | 72,570 | 43 |
| `git diff -U0` | 289,974 | 9,606 | 72,494 | 41 |
| `review diff` | 374,302 | 10,173 | 93,576 | 807 |
| `review summary` | 23,051 | 368 | 5,763 | 721 |
| `git diff \| review diff` | 321,472 | 9,181 | 80,368 | 18 |
| `git diff \| review summary` | 3,833 | 103 | 959 | 16 |
| **multi-language import** |  |  |  |  |
| `git diff` | 1,072,270 | 21,668 | 268,068 | 39 |
| `git diff -U0` | 1,070,995 | 21,628 | 267,749 | 28 |
| `review diff` | 1,183,432 | 21,853 | 295,858 | 1,074 |
| `review summary` | 49,127 | 689 | 12,282 | 922 |
| `git diff \| review diff` | 1,049,932 | 19,761 | 262,483 | 29 |
| `git diff \| review summary` | 13,280 | 254 | 3,320 | 28 |
| **dependency upgrade** |  |  |  |  |
| `git diff` | 264,825 | 7,426 | 66,207 | 23 |
| `git diff -U0` | 262,067 | 6,646 | 65,517 | 23 |
| `review diff` | 22,796 | 512 | 5,699 | 361 |
| `review summary` | 1,670 | 41 | 418 | 366 |
| `git diff \| review diff` | 21,289 | 455 | 5,323 | 14 |
| `git diff \| review summary` | 884 | 30 | 221 | 14 |
| **feature** |  |  |  |  |
| `git diff` | 75,698 | 2,064 | 18,925 | 21 |
| `git diff -U0` | 75,980 | 1,838 | 18,995 | 22 |
| `review diff` | 68,154 | 1,400 | 17,039 | 400 |
| `review summary` | 5,833 | 86 | 1,459 | 466 |
| `git diff \| review diff` | 64,970 | 1,323 | 16,243 | 12 |
| `git diff \| review summary` | 807 | 29 | 202 | 12 |
| **workflows and lockfile** |  |  |  |  |
| `git diff` | 16,379 | 442 | 4,095 | 20 |
| `git diff -U0` | 13,168 | 369 | 3,292 | 23 |
| `review diff` | 7,160 | 149 | 1,790 | 322 |
| `review summary` | 708 | 21 | 177 | 311 |
| `git diff \| review diff` | 7,071 | 145 | 1,768 | 12 |
| `git diff \| review summary` | 493 | 17 | 124 | 15 |

## Tokens and reduction

| Range | git diff | git diff -U0 | review diff | review summary | pipe diff | pipe summary |
| --- | --: | --: | --: | --: | --: | --: |
| small fix | 171 | 104 | 88 | 86 | 85 | 49 |
| feature with tests | 5,563 | 3,503 | 3,993 | 715 | 3,538 | 105 |
| feature series | 11,148 | 9,469 | 10,770 | 2,001 | 9,840 | 154 |
| refactor | 734 | 633 | 468 | 224 | 650 | 69 |
| large deletion | 76,299 | 74,576 | 3,263 | 6,410 | 3,126 | 1,221 |
| large move in | 72,570 | 72,494 | 93,576 | 5,763 | 80,368 | 959 |
| multi-language import | 268,068 | 267,749 | 295,858 | 12,282 | 262,483 | 3,320 |
| dependency upgrade | 66,207 | 65,517 | 5,699 | 418 | 5,323 | 221 |
| feature | 18,925 | 18,995 | 17,039 | 1,459 | 16,243 | 202 |
| workflows and lockfile | 4,095 | 3,292 | 1,790 | 177 | 1,768 | 124 |
| **Total** | **523,780** | **516,332** | **432,544** | **29,535** | **383,424** | **6,424** |

Change in tokens against `git diff`; negative is smaller.

| Range | review diff | review summary | pipe diff | pipe summary |
| --- | --: | --: | --: | --: |
| small fix | -49% | -50% | -50% | -71% |
| feature with tests | -28% | -87% | -36% | -98% |
| feature series | -3% | -82% | -12% | -99% |
| refactor | -36% | -69% | -11% | -91% |
| large deletion | -96% | -92% | -96% | -98% |
| large move in | +29% | -92% | +11% | -99% |
| multi-language import | +10% | -95% | -2% | -99% |
| dependency upgrade | -91% | -99% | -92% | -100% |
| feature | -10% | -92% | -14% | -99% |
| workflows and lockfile | -56% | -96% | -57% | -97% |
| **Total** | **-17%** | **-94%** | **-27%** | **-99%** |

Change in tokens against `git diff -U0`; negative is smaller.

| Range | review diff | review summary | pipe diff | pipe summary |
| --- | --: | --: | --: | --: |
| small fix | -15% | -17% | -18% | -53% |
| feature with tests | +14% | -80% | +1% | -97% |
| feature series | +14% | -79% | +4% | -98% |
| refactor | -26% | -65% | +3% | -89% |
| large deletion | -96% | -91% | -96% | -98% |
| large move in | +29% | -92% | +11% | -99% |
| multi-language import | +10% | -95% | -2% | -99% |
| dependency upgrade | -91% | -99% | -92% | -100% |
| feature | -10% | -92% | -14% | -99% |
| workflows and lockfile | -46% | -95% | -46% | -96% |
| **Total** | **-16%** | **-94%** | **-26%** | **-99%** |

Total median ms: git diff 249, git diff -U0 234, review diff 4,956, review summary 4,783, git diff \| review diff 147, git diff \| review summary 144

## Retention and collapsed lines

| Range | Added lines | Retained (diff) | Retained (pipe) | Removed lines | Shown | Collapsed, file deleted | Collapsed, symbol removed | Collapsed share | Lost |
| --- | --: | --: | --: | --: | --: | --: | --: | --: | --: |
| small fix | 1 | 100.0% | 100.0% | 1 | 1 | 0 | 0 | 0% | 0 |
| feature with tests | 221 | 100.0% | 100.0% | 7 | 7 | 0 | 0 | 0% | 0 |
| feature series | 806 | 100.0% | 100.0% | 103 | 60 | 0 | 43 | 42% | 0 |
| refactor | 36 | 100.0% | 100.0% | 48 | 4 | 0 | 44 | 92% | 0 |
| large deletion | 59 | 100.0% | 100.0% | 8900 | 56 | 8844 | 0 | 99% | 0 |
| large move in | 8985 | 100.0% | 100.0% | 2 | 2 | 0 | 0 | 0% | 0 |
| multi-language import | 19257 | 100.0% | 100.0% | 5 | 5 | 0 | 0 | 0% | 0 |
| dependency upgrade | 233 | 100.0% | 100.0% | 237 | 145 | 92 | 0 | 39% | 0 |
| feature | 780 | 100.0% | 100.0% | 905 | 461 | 341 | 103 | 49% | 0 |
| workflows and lockfile | 104 | 100.0% | 100.0% | 13 | 13 | 0 | 0 | 0% | 0 |
| **Total** | 30482 | **100.0%** | **100.0%** | 10221 | 754 | 9277 | 190 | **93%** | 0 |

Collapsed removed lines are named by their file (`deleted, N lines`) or their symbol (`removed ... lines S-E`):
- small fix: 0 deleted files, 0 removed symbols, line counts of deleted files match: yes
- feature with tests: 0 deleted files, 0 removed symbols, line counts of deleted files match: yes
- feature series: 0 deleted files, 7 removed symbols, line counts of deleted files match: yes
- refactor: 0 deleted files, 4 removed symbols, line counts of deleted files match: yes
- large deletion: 90 deleted files, 0 removed symbols, line counts of deleted files match: yes
- large move in: 0 deleted files, 0 removed symbols, line counts of deleted files match: yes
- multi-language import: 0 deleted files, 0 removed symbols, line counts of deleted files match: yes
- dependency upgrade: 4 deleted files, 0 removed symbols, line counts of deleted files match: yes
- feature: 1 deleted files, 15 removed symbols, line counts of deleted files match: yes
- workflows and lockfile: 0 deleted files, 0 removed symbols, line counts of deleted files match: yes


## Attribution

| Range | Changed lines shown | In a named symbol | Outside a symbol, parsed file | File without symbols | Attributed, all | Attributed, parsed files | Listed twice |
| --- | --: | --: | --: | --: | --: | --: | --: |
| small fix | 2 | 2 | 0 | 0 | 100% | 100% | 0 |
| feature with tests | 228 | 167 | 38 | 23 | 73% | 81% | 0 |
| feature series | 866 | 710 | 156 | 0 | 82% | 82% | 0 |
| refactor | 40 | 22 | 18 | 0 | 55% | 55% | 0 |
| large deletion | 115 | 0 | 102 | 13 | 0% | 0% | 0 |
| large move in | 8987 | 4987 | 1466 | 2534 | 55% | 77% | 0 |
| multi-language import | 19262 | 12696 | 2338 | 4228 | 66% | 84% | 0 |
| dependency upgrade | 401 | 20 | 158 | 223 | 5% | 11% | 0 |
| feature | 1241 | 291 | 501 | 449 | 23% | 37% | 0 |
| workflows and lockfile | 117 | 5 | 5 | 107 | 4% | 50% | 0 |
| **Total** | 31259 | 18900 | 4782 | 7577 | **60%** | **80%** | 0 |

## Where the tokens of `git diff` go

| Range | git diff | Context | Headers | Lockfile | Generated or minified | Vendored | Binary | Collapsed deletions | Kept | review diff |
| --- | --: | --: | --: | --: | --: | --: | --: | --: | --: | --: |
| small fix | 171 | 66 | 38 | 0 | 0 | 0 | 0 | 0 | 68 | 88 |
| feature with tests | 5,563 | 2,085 | 259 | 0 | 0 | 0 | 0 | 0 | 3,220 | 3,993 |
| feature series | 11,148 | 2,055 | 482 | 0 | 0 | 0 | 0 | 234 | 8,378 | 10,770 |
| refactor | 734 | 101 | 126 | 0 | 0 | 0 | 0 | 282 | 226 | 468 |
| large deletion | 76,299 | 1,842 | 5,165 | 203 | 0 | 0 | 465 | 66,599 | 2,027 | 3,263 |
| large move in | 72,570 | 75 | 3,933 | 113 | 0 | 0 | 395 | 0 | 68,055 | 93,576 |
| multi-language import | 268,068 | 369 | 13,003 | 5,309 | 15,830 | 0 | 0 | 0 | 233,559 | 295,858 |
| dependency upgrade | 66,207 | 1,414 | 775 | 58,620 | 0 | 0 | 0 | 685 | 4,714 | 5,699 |
| feature | 18,925 | 1,225 | 707 | 229 | 0 | 0 | 0 | 3,187 | 13,579 | 17,039 |
| workflows and lockfile | 4,095 | 820 | 353 | 1,341 | 0 | 0 | 0 | 0 | 1,583 | 1,790 |
| **Total** | **523,780** | **10,048** | **24,837** | **65,813** | **15,830** | **0** | **859** | **70,986** | **335,405** | **432,544** |

Skipped-file reasons are classified here from the patch (binary marker, lockfile name, vendor path, otherwise generated or minified) and checked against the counts in review's JSON:
- small fix: matches (review none, patch none)
- feature with tests: matches (review none, patch none)
- feature series: matches (review none, patch none)
- refactor: matches (review none, patch none)
- large deletion: matches (review {'lockfile': 1, 'binary': 9}, patch {'lockfile': 1, 'binary': 9})
- large move in: matches (review {'lockfile': 1, 'binary': 9}, patch {'lockfile': 1, 'binary': 9})
- multi-language import: matches (review {'lockfile': 3, 'generated': 6}, patch {'lockfile': 3, 'generated': 6})
- dependency upgrade: matches (review {'lockfile': 1}, patch {'lockfile': 1})
- feature: matches (review {'lockfile': 1}, patch {'lockfile': 1})
- workflows and lockfile: matches (review {'lockfile': 1}, patch {'lockfile': 1})

## Findings

Only what the tables show.

- **Retention is 100%.** All 30,482 added lines in non-skipped files appear in `review diff`, in the range form and in the pipe form, in every range. No removed line was lost: each was shown or collapsed under a named file or symbol. The script prints a `LOSS` line for any missing line; there are none.
- **Collapsing is where the saving comes from.** Of 10,221 removed lines in non-skipped files, 9,467 (93%) were collapsed: 9,277 under 95 deleted files and 190 under removed symbols (11 symbols in three ranges). The large deletion shrinks from 76,299 to 3,263 tokens (-96%).
- **Lockfiles and collapsed deletions dominate the noise.** Of the 523,780 tokens of the default `git diff`, lockfiles are 65,813 (12.6%), collapsed deletions 70,986 (13.6%), headers 24,837 (4.7%), generated or minified files 15,830 (3.0%), context 10,048 (1.9%) and binary notices 859 (0.2%). 64% is changed lines that review keeps.
- **`review diff` is not always smaller than the raw diff.** Over the corpus it is 17% smaller than `git diff` and 16% smaller than `git diff -U0`. It is larger when the change is mostly new files: +29% for 106 added files and +10% for the multi-language import against `git diff`, and +14% against `git diff -U0` for the two Go features. Every changed line carries a line number and an indent, and each symbol has a heading line. The pipe form has no symbol headings and is smaller in those ranges (+11% and -2%).
- **Where `review diff` is smaller, it is by 3% to 96%.** The three ranges with lockfiles or deletions account for nearly all of the saving: large deletion -96%, dependency upgrade -91%, workflows and lockfile -56% against `git diff`.
- **Context is a small part of the baseline.** `git diff -U0` is 1.4% smaller than `git diff` over the corpus, so the choice of baseline changes the total by about one point.
- **`review summary` is 94% smaller than `git diff`** and `git diff \| review summary` is 99% smaller. The summary lists every removed symbol, so on the large deletion it is larger than `review diff` (6,410 against 3,263 tokens). The pipe summary has no symbols or complexity, only counts.
- **Attribution is 60% overall and 80% in parsed files.** 18,900 of 31,259 changed lines sit under a named symbol. The rest are outside a symbol in a parsed file, mostly imports and top-level code (4,782 lines), or in files without symbols (7,577 lines). Ranges dominated by documentation, JSON or YAML score low (4% to 23%).
- **Time.** Range-form review took 0.26 to 1.1 s per call and `git diff` 17 to 43 ms. The pipe form took 11 to 29 ms. The range form includes parsing both sides of every changed file.
- **Skip counts agree.** The skipped files found in each patch by name and marker match the counts review reports, in every range.
