# Benchmark: review and a raw git diff

An AI reviewer that reads a raw `git diff` pays for context lines, headers, lockfiles, binary notices and the body of every deleted file. This report measures how much of that review removes, and checks with counts that it does not drop changed lines. It compares `review diff` and `review summary`, each on a commit range and on a patch piped from git, with `git diff`, `git diff -U1` and `git diff -U0`.

The numbers were taken at review commit `da80100`. `review diff` shows one unchanged line above and below each run of changed lines, as `git diff -U1` does. `review summary` is the reviewer brief at that commit: a ranked "look at" list and aggregates, including the sensitive-file, dependency, workflow and credential facts, not the full fact list. Earlier runs are kept only as a one-line comparison in the findings: `782505c` (before formatting-only runs collapsed in diff and the formatting-aware look-at sizes), `6b81099` (before the sensitive-file, dependency, workflow and credential facts in the brief), `af6aa1e` (before the brief, complexity and the once-per-run line numbers) and `6cccaf0` (before the context lines).

## Setup

|         |                                                                                                                                         |
| ------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| Commit  | `da80100`, built with `CGO_ENABLED=0 go build` from `git archive da80100`                                                               |
| Machine | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.5, git 2.54.0                                                                       |
| Corpus  | 10 fixed ranges `A...B` in 5 local repositories, pinned by full SHA in the script (table below)                                         |
| Method  | Five runs per command. The tables show the median wall time. Tokens are ceil(bytes / 4), the rule the other scoutbin tools budget with. |
| Script  | [scripts/bench/compare.py](scripts/bench/compare.py)                                                                                    |

Re-run: build review from the commit to measure (`git archive <sha> | tar -x -C <emptydir>`, then `CGO_ENABLED=0 go build` there), then `python3 -I scripts/bench/compare.py <review-binary> [<code-root>]`. The code root holds `scoutbin/{explore,pin,syntax,digest,spine}` and `i4n` (default `~/code`). The repositories are only read, and `HOME` is redirected so no personal git or review setting applies. The run takes about 90 seconds. The script parses the text diff format (runs headed `@@ -old +new @@`, lines prefixed `+`, `-` or a space for context, line numbers counted from the run start), so a format change needs a parser change.

The machine was not idle: the load average was 5 to 10 with an editor and a security scanner running. Treat absolute times as an upper bound.

## Method

- **Baselines.** `git diff A...B` (3 lines of context), `git diff -U1 A...B` and `git diff -U0 A...B`. `-U1` is the closest baseline, since review shows one context line on each side of a run. `-U0` is the floor: no context at all. The reduction is given against all three.
- **Review outputs.** `review diff A...B`, `review summary A...B`, and the pipe forms `git diff A...B | review diff` and `| review summary`. The pipe forms time review alone, fed the patch git printed. The git time is in the baseline rows. The pipe form reads no repository, so it runs outside one.
- **Percentages.** Change in tokens against a baseline. Negative means review is smaller.
- **Quality** is a set of deterministic counts, with no model judging. It measures:
  - _Retention:_ the share of added lines in non-skipped files of the raw patch that appear, by path, line number and text, in the text of `review diff`. Context lines (prefixed with a space) advance the line numbers and are not counted as shown added or removed lines. The range form is compared with `git diff --histogram -U0 --find-renames`, the flags review uses itself. The pipe form is compared with the default `git diff` it was fed. Removed lines are classified as shown, collapsed or lost.
  - _Collapsed:_ removed lines not shown because their file was deleted (`path (deleted, N lines)`), their symbol was removed (`removed ... lines S-E`, matched on the old line range) or they sit in a run of changed lines that only change formatting. Such a run is collapsed by `review diff` into one line, `formatting only, N lines (old S-E, new S-E)`; its removed lines count as collapsed (formatting) and its added lines as retained. The script checks that the line count of each deleted file matches the raw patch.
  - _Attribution:_ of the changed lines review shows, how many sit under a named symbol, how many are outside any symbol in a parsed file, and how many are in a file without symbols (documentation, JSON, YAML). Context lines are not counted. From `review diff --json`.
  - _Noise:_ the bytes of the default `git diff`, split by what they hold, as tokens. Skipped files count whole (headers and content) under their reason. Headers are `diff --git`, `index`, mode, rename and `---`/`+++` lines of the kept files. Hunk headers (`@@`) and changed lines are "kept". The columns round per column, so a row can differ from its total by a token.
- **What quality does not measure.** Whether a reviewer finds more or fewer bugs with the output. Whether the symbol grouping is correct. Whether a line sits under the right symbol, only that it is shown at the right path and line. Whether the brief ranks the right things first, or whether its facts (complexity, API changes) are right. Removed lines in the pipe form are not classified. The corpus is the work of one author, mostly Go with one TypeScript repository, so the skipped reasons are lockfile, binary and generated only; no vendored or minified file occurs.

## Corpus

| Range                  | Repository       | Shape                                     | Commits             | Files | Skipped |  Added | Removed |
| ---------------------- | ---------------- | ----------------------------------------- | ------------------- | ----: | ------: | -----: | ------: |
| small fix              | scoutbin/explore | Go, one line                              | `98548e4...d7b6b28` |     1 |       0 |      1 |       1 |
| feature with tests     | scoutbin/explore | Go, new file, spec and tests              | `edf836b...a0ac12f` |     7 |       0 |    221 |       7 |
| feature series         | scoutbin/explore | Go, three commits                         | `81f5263...7aff854` |    13 |       0 |    806 |     103 |
| refactor               | scoutbin/pin     | Go, shared code moved between engines     | `adc2424...507183a` |     3 |       0 |     36 |      48 |
| large deletion         | scoutbin/explore | Go, 90 files deleted, binary and lockfile | `509d36a...26bc4a8` |   131 |      10 |     61 |   8,900 |
| large move in          | scoutbin/syntax  | Go, 106 files added, binary               | `4743014...91324a0` |   106 |      10 |  8,989 |       2 |
| multi-language import  | scoutbin/digest  | Go, Java, C#, Python, Node, lockfiles     | `55057e5...a8d6b10` |   256 |       7 | 20,088 |       5 |
| dependency upgrade     | i4n              | TypeScript, lockfile                      | `b408f70...f91f787` |    22 |       1 |  1,141 |   4,541 |
| feature                | i4n              | TypeScript                                | `f91f787...0d6c7a5` |    22 |       1 |    784 |     909 |
| workflows and lockfile | scoutbin/spine   | YAML, JSON, Go, pnpm lockfile             | `601985a...80e5dac` |    11 |       1 |    286 |      13 |

## Output size and time

| Command                      |     Bytes |  Lines |  Tokens | Median ms |
| ---------------------------- | --------: | -----: | ------: | --------: |
| **small fix**                |           |        |         |           |
| `git diff`                   |       681 |     13 |     171 |        20 |
| `git diff -U1`               |       498 |      9 |     125 |        22 |
| `git diff -U0`               |       415 |      7 |     104 |        21 |
| `review diff`                |       432 |      9 |     108 |       297 |
| `review summary`             |       386 |      9 |      97 |       230 |
| `git diff \| review diff`    |       421 |      8 |     106 |        12 |
| `git diff \| review summary` |       309 |      9 |      78 |        12 |
| **feature with tests**       |           |        |         |           |
| `git diff`                   |    22,252 |    370 |   5,563 |        21 |
| `git diff -U1`               |    18,783 |    308 |   4,696 |        20 |
| `git diff -U0`               |    14,010 |    275 |   3,503 |        20 |
| `review diff`                |    18,797 |    316 |   4,700 |       204 |
| `review summary`             |     1,115 |     17 |     279 |       209 |
| `git diff \| review diff`    |    17,937 |    288 |   4,485 |        12 |
| `git diff \| review summary` |       994 |     16 |     249 |        13 |
| **feature series**           |           |        |         |           |
| `git diff`                   |    44,591 |  1,281 |  11,148 |        27 |
| `git diff -U1`               |    40,504 |  1,123 |  10,126 |        31 |
| `git diff -U0`               |    37,874 |  1,027 |   9,469 |        26 |
| `review diff`                |    41,269 |  1,194 |  10,318 |       263 |
| `review summary`             |       732 |     13 |     183 |       257 |
| `git diff \| review diff`    |    38,573 |  1,082 |   9,644 |        13 |
| `git diff \| review summary` |     1,229 |     18 |     308 |        12 |
| **refactor**                 |           |        |         |           |
| `git diff`                   |     2,933 |    112 |     734 |        24 |
| `git diff -U1`               |     2,652 |    104 |     663 |        18 |
| `git diff -U0`               |     2,531 |    100 |     633 |        18 |
| `review diff`                |     1,611 |     56 |     403 |       191 |
| `review summary`             |       423 |     10 |     106 |       169 |
| `git diff \| review diff`    |     2,299 |     96 |     575 |        12 |
| `git diff \| review summary` |       640 |     12 |     160 |        12 |
| **large deletion**           |           |        |         |           |
| `git diff`                   |   305,194 |  9,964 |  76,299 |        28 |
| `git diff -U1`               |   301,674 |  9,827 |  75,419 |        28 |
| `git diff -U0`               |   298,303 |  9,732 |  74,576 |        31 |
| `review diff`                |    16,828 |    407 |   4,207 |       568 |
| `review summary`             |       750 |     15 |     188 |       653 |
| `git diff \| review diff`    |    16,712 |    407 |   4,178 |        20 |
| `git diff \| review summary` |       936 |     20 |     234 |        21 |
| **large move in**            |           |        |         |           |
| `git diff`                   |   290,280 |  9,616 |  72,570 |        38 |
| `git diff -U1`               |   290,004 |  9,610 |  72,501 |        37 |
| `git diff -U0`               |   289,974 |  9,606 |  72,494 |        36 |
| `review diff`                |   275,718 |  9,195 |  68,930 |       467 |
| `review summary`             |     1,435 |     21 |     359 |       478 |
| `git diff \| review diff`    |   275,718 |  9,195 |  68,930 |        24 |
| `git diff \| review summary` |       911 |     19 |     228 |        20 |
| **multi-language import**    |           |        |         |           |
| `git diff`                   | 1,072,270 | 21,668 | 268,068 |        34 |
| `git diff -U1`               | 1,071,082 | 21,642 | 267,771 |        34 |
| `git diff -U0`               | 1,070,995 | 21,628 | 267,749 |        34 |
| `review diff`                |   992,565 | 19,953 | 248,142 |       850 |
| `review summary`             |     1,240 |     21 |     310 |       814 |
| `git diff \| review diff`    |   990,197 | 19,870 | 247,550 |        53 |
| `git diff \| review summary` |       932 |     19 |     233 |        48 |
| **dependency upgrade**       |           |        |         |           |
| `git diff`                   |   264,825 |  7,426 |  66,207 |        25 |
| `git diff -U1`               |   260,853 |  7,170 |  65,214 |        25 |
| `git diff -U0`               |   262,067 |  6,646 |  65,517 |        26 |
| `review diff`                |    23,152 |    608 |   5,788 |       385 |
| `review summary`             |     1,482 |     22 |     371 |       313 |
| `git diff \| review diff`    |    22,895 |    604 |   5,724 |        18 |
| `git diff \| review summary` |       928 |     20 |     232 |        16 |
| **feature**                  |           |        |         |           |
| `git diff`                   |    75,698 |  2,064 |  18,925 |        25 |
| `git diff -U1`               |    73,249 |  1,946 |  18,313 |        24 |
| `git diff -U0`               |    75,980 |  1,838 |  18,995 |        24 |
| `review diff`                |    61,403 |  1,543 |  15,351 |       418 |
| `review summary`             |     1,524 |     22 |     381 |       389 |
| `git diff \| review diff`    |    60,824 |  1,517 |  15,206 |        14 |
| `git diff \| review summary` |     1,173 |     20 |     294 |        13 |
| **workflows and lockfile**   |           |        |         |           |
| `git diff`                   |    16,379 |    442 |   4,095 |        21 |
| `git diff -U1`               |    14,192 |    397 |   3,548 |        23 |
| `git diff -U0`               |    13,168 |    369 |   3,292 |        20 |
| `review diff`                |     7,127 |    169 |   1,782 |       221 |
| `review summary`             |     1,185 |     20 |     297 |       220 |
| `git diff \| review diff`    |     7,083 |    168 |   1,771 |        13 |
| `git diff \| review summary` |     1,292 |     19 |     323 |        14 |

## Tokens and reduction

| Range                  |    git diff | git diff -U1 | git diff -U0 | review diff | review summary |   pipe diff | pipe summary |
| ---------------------- | ----------: | -----------: | -----------: | ----------: | -------------: | ----------: | -----------: |
| small fix              |         171 |          125 |          104 |         108 |             97 |         106 |           78 |
| feature with tests     |       5,563 |        4,696 |        3,503 |       4,700 |            279 |       4,485 |          249 |
| feature series         |      11,148 |       10,126 |        9,469 |      10,318 |            183 |       9,644 |          308 |
| refactor               |         734 |          663 |          633 |         403 |            106 |         575 |          160 |
| large deletion         |      76,299 |       75,419 |       74,576 |       4,207 |            188 |       4,178 |          234 |
| large move in          |      72,570 |       72,501 |       72,494 |      68,930 |            359 |      68,930 |          228 |
| multi-language import  |     268,068 |      267,771 |      267,749 |     248,142 |            310 |     247,550 |          233 |
| dependency upgrade     |      66,207 |       65,214 |       65,517 |       5,788 |            371 |       5,724 |          232 |
| feature                |      18,925 |       18,313 |       18,995 |      15,351 |            381 |      15,206 |          294 |
| workflows and lockfile |       4,095 |        3,548 |        3,292 |       1,782 |            297 |       1,771 |          323 |
| **Total**              | **523,780** |  **518,376** |  **516,332** | **359,729** |      **2,571** | **358,169** |    **2,339** |

Change in tokens against `git diff`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -36.8% |         -43.3% |     -38.0% |       -54.4% |
| feature with tests     |      -15.5% |         -95.0% |     -19.4% |       -95.5% |
| feature series         |       -7.4% |         -98.4% |     -13.5% |       -97.2% |
| refactor               |      -45.1% |         -85.6% |     -21.7% |       -78.2% |
| large deletion         |      -94.5% |         -99.8% |     -94.5% |       -99.7% |
| large move in          |       -5.0% |         -99.5% |      -5.0% |       -99.7% |
| multi-language import  |       -7.4% |         -99.9% |      -7.7% |       -99.9% |
| dependency upgrade     |      -91.3% |         -99.4% |     -91.4% |       -99.6% |
| feature                |      -18.9% |         -98.0% |     -19.7% |       -98.4% |
| workflows and lockfile |      -56.5% |         -92.7% |     -56.8% |       -92.1% |
| **Total**              |  **-31.3%** |     **-99.5%** | **-31.6%** |   **-99.6%** |

Change in tokens against `git diff -U1`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -13.6% |         -22.4% |     -15.2% |       -37.6% |
| feature with tests     |       +0.1% |         -94.1% |      -4.5% |       -94.7% |
| feature series         |       +1.9% |         -98.2% |      -4.8% |       -97.0% |
| refactor               |      -39.2% |         -84.0% |     -13.3% |       -75.9% |
| large deletion         |      -94.4% |         -99.8% |     -94.5% |       -99.7% |
| large move in          |       -4.9% |         -99.5% |      -4.9% |       -99.7% |
| multi-language import  |       -7.3% |         -99.9% |      -7.6% |       -99.9% |
| dependency upgrade     |      -91.1% |         -99.4% |     -91.2% |       -99.6% |
| feature                |      -16.2% |         -97.9% |     -17.0% |       -98.4% |
| workflows and lockfile |      -49.8% |         -91.6% |     -50.1% |       -90.9% |
| **Total**              |  **-30.6%** |     **-99.5%** | **-30.9%** |   **-99.5%** |

Change in tokens against `git diff -U0`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |       +3.8% |          -6.7% |      +1.9% |       -25.0% |
| feature with tests     |      +34.2% |         -92.0% |     +28.0% |       -92.9% |
| feature series         |       +9.0% |         -98.1% |      +1.8% |       -96.7% |
| refactor               |      -36.3% |         -83.3% |      -9.2% |       -74.7% |
| large deletion         |      -94.4% |         -99.7% |     -94.4% |       -99.7% |
| large move in          |       -4.9% |         -99.5% |      -4.9% |       -99.7% |
| multi-language import  |       -7.3% |         -99.9% |      -7.5% |       -99.9% |
| dependency upgrade     |      -91.2% |         -99.4% |     -91.3% |       -99.6% |
| feature                |      -19.2% |         -98.0% |     -19.9% |       -98.5% |
| workflows and lockfile |      -45.9% |         -91.0% |     -46.2% |       -90.2% |
| **Total**              |  **-30.3%** |     **-99.5%** | **-30.6%** |   **-99.5%** |

Total median ms: git diff 264, git diff -U1 262, git diff -U0 256, review diff 3,864, review summary 3,732, git diff \| review diff 191, git diff \| review summary 182

## Retention and collapsed lines

| Range                  | Added lines | Retained (diff) | Retained (pipe) | Removed lines | Shown | Collapsed, file deleted | Collapsed, symbol removed | Collapsed, formatting only | Collapsed share | Lost |
| ---------------------- | ----------: | --------------: | --------------: | ------------: | ----: | ----------------------: | ------------------------: | -------------------------: | --------------: | ---: |
| small fix              |           1 |          100.0% |          100.0% |             1 |     1 |                       0 |                         0 |                          0 |              0% |    0 |
| feature with tests     |         221 |          100.0% |          100.0% |             7 |     7 |                       0 |                         0 |                          0 |              0% |    0 |
| feature series         |         806 |          100.0% |          100.0% |           103 |    55 |                       0 |                        48 |                          0 |             47% |    0 |
| refactor               |          36 |          100.0% |          100.0% |            48 |     4 |                       0 |                        44 |                          0 |             92% |    0 |
| large deletion         |          59 |          100.0% |          100.0% |          8900 |    56 |                    8844 |                         0 |                          0 |             99% |    0 |
| large move in          |        8985 |          100.0% |          100.0% |             2 |     2 |                       0 |                         0 |                          0 |              0% |    0 |
| multi-language import  |       19339 |          100.0% |          100.0% |             5 |     5 |                       0 |                         0 |                          0 |              0% |    0 |
| dependency upgrade     |         233 |          100.0% |          100.0% |           237 |   143 |                      92 |                         0 |                          2 |             40% |    0 |
| feature                |         780 |          100.0% |          100.0% |           905 |   461 |                     341 |                       103 |                          0 |             49% |    0 |
| workflows and lockfile |         104 |          100.0% |          100.0% |            13 |     9 |                       0 |                         0 |                          4 |             31% |    0 |
| **Total**              |       30564 |      **100.0%** |      **100.0%** |         10221 |   743 |                    9277 |                       195 |                          6 |         **93%** |    0 |

Collapsed removed lines are named by their file (`deleted, N lines`), their symbol (`removed ... lines S-E`) or a `formatting only` marker (added lines in such a run count as retained):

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

| Range                  | Changed lines shown | In a named symbol | Outside a symbol, parsed file | File without symbols | Attributed, all | Attributed, parsed files | Listed twice |
| ---------------------- | ------------------: | ----------------: | ----------------------------: | -------------------: | --------------: | -----------------------: | -----------: |
| small fix              |                   2 |                 2 |                             0 |                    0 |            100% |                     100% |            0 |
| feature with tests     |                 228 |               181 |                            24 |                   23 |             79% |                      88% |            0 |
| feature series         |                 861 |               788 |                            73 |                    0 |             92% |                      92% |            0 |
| refactor               |                  40 |                22 |                            18 |                    0 |             55% |                      55% |            0 |
| large deletion         |                 115 |                 0 |                           102 |                   13 |              0% |                       0% |            0 |
| large move in          |                8987 |              5337 |                          1116 |                 2534 |             59% |                      83% |            0 |
| multi-language import  |               19344 |             13095 |                          1939 |                 4310 |             68% |                      87% |            0 |
| dependency upgrade     |                 397 |                16 |                           158 |                  223 |              4% |                       9% |            0 |
| feature                |                1241 |               292 |                           500 |                  449 |             24% |                      37% |            0 |
| workflows and lockfile |                 109 |                 5 |                             5 |                   99 |              5% |                      50% |            0 |
| **Total**              |               31324 |             19738 |                          3935 |                 7651 |         **63%** |                  **83%** |            0 |

## Where the tokens of `git diff` go

| Range                  |    git diff |    Context |    Headers |   Lockfile | Generated or minified | Vendored |  Binary | Collapsed deletions |        Kept | review diff |
| ---------------------- | ----------: | ---------: | ---------: | ---------: | --------------------: | -------: | ------: | ------------------: | ----------: | ----------: |
| small fix              |         171 |         66 |         38 |          0 |                     0 |        0 |       0 |                   0 |          68 |         108 |
| feature with tests     |       5,563 |      2,085 |        259 |          0 |                     0 |        0 |       0 |                   0 |       3,220 |       4,700 |
| feature series         |      11,148 |      2,055 |        482 |          0 |                     0 |        0 |       0 |                 315 |       8,297 |      10,318 |
| refactor               |         734 |        101 |        126 |          0 |                     0 |        0 |       0 |                 282 |         226 |         403 |
| large deletion         |      76,299 |      1,842 |      5,165 |        203 |                     0 |        0 |     465 |              66,599 |       2,027 |       4,207 |
| large move in          |      72,570 |         75 |      3,933 |        113 |                     0 |        0 |     395 |                   0 |      68,055 |      68,930 |
| multi-language import  |     268,068 |        369 |     13,121 |      5,309 |                 4,821 |        0 |       0 |                   0 |     244,449 |     248,142 |
| dependency upgrade     |      66,207 |      1,414 |        775 |     58,620 |                     0 |        0 |       0 |                 690 |       4,709 |       5,788 |
| feature                |      18,925 |      1,225 |        707 |        229 |                     0 |        0 |       0 |               3,187 |      13,579 |      15,351 |
| workflows and lockfile |       4,095 |        820 |        353 |      1,341 |                     0 |        0 |       0 |                  58 |       1,526 |       1,782 |
| **Total**              | **523,780** | **10,048** | **24,955** | **65,813** |             **4,821** |    **0** | **859** |          **71,130** | **346,152** | **359,729** |

Skipped-file reasons are classified here from the patch (binary marker, lockfile name, a first path segment of `vendor/` or `node_modules/`, otherwise generated or minified) and checked against the counts in review's JSON:

- small fix: matches (review none, patch none)
- feature with tests: matches (review none, patch none)
- feature series: matches (review none, patch none)
- refactor: matches (review none, patch none)
- large deletion: matches (review {'lockfile': 1, 'binary': 9}, patch {'lockfile': 1, 'binary': 9})
- large move in: matches (review {'lockfile': 1, 'binary': 9}, patch {'lockfile': 1, 'binary': 9})
- multi-language import: matches (review {'lockfile': 3, 'generated': 4}, patch {'lockfile': 3, 'generated': 4})
- dependency upgrade: matches (review {'lockfile': 1}, patch {'lockfile': 1})
- feature: matches (review {'lockfile': 1}, patch {'lockfile': 1})
- workflows and lockfile: matches (review {'lockfile': 1}, patch {'lockfile': 1})

## Findings

Only what the tables show.

- **Retention is 100%.** All 30,564 added lines in non-skipped files appear in `review diff`, in the range form and in the pipe form, in every range. No removed line was lost: each was shown or collapsed under a named file, a named symbol or a formatting-only marker. The script prints a `LOSS` line for any missing line; there are none.
- **`review diff` is 31.3% smaller than `git diff`, 30.6% smaller than `git diff -U1` and 30.3% smaller than `git diff -U0`** over the corpus (359,729 against 523,780, 518,376 and 516,332 tokens). The pipe diff is 31.6%, 30.9% and 30.6% smaller (358,169). Earlier runs of `review diff` were 17% smaller than `git diff` at `af6aa1e` (432,544 tokens), 34.1% smaller at `6cccaf0` (345,060 tokens, before it showed context) and 31.3% smaller at `782505c` (359,914 tokens, before formatting-only runs were collapsed). Of the 14,669 tokens it grew since `6cccaf0`, 11,060 are in the multi-language import, where two generated files are no longer skipped (237,082 to 248,142 tokens). Most of the rest is in ranges that gained context lines, such as the feature with tests (+1,220) and the large deletion (+982).
- **Two ranges are as large as or larger than `git diff -U1`.** The three-commit feature series is +1.9% (10,318 against 10,126 tokens) and the feature with tests is +0.1% (4,700 against 4,696). Against `git diff -U0`, which has no context, three ranges are larger: the feature with tests +34.2%, the feature series +9.0% and the small fix +3.8%. No range is larger than `git diff`, and no pipe diff is larger than `git diff` or `git diff -U1`.
- **The saving is uneven.** Large deletion (-94.5%), dependency upgrade (-91.3%) and workflows with a lockfile (-56.5%) account for most of it. At `782505c` the last two were -91.2% and -52.2%. Against `git diff -U1`, the feature with tests, the two added-file ranges, the multi-language import and the TypeScript feature are 0.1% larger to 16.2% smaller; the feature series is 1.9% larger.
- **Collapsing and skipping carry the saving.** Of 10,221 removed lines in non-skipped files, 9,478 (93%) were collapsed: 9,277 under 95 deleted files, 195 under 26 removed symbols in three ranges and 6 as formatting only in two ranges (2 in the dependency upgrade, 4 in the workflows and lockfile). Of the 523,780 tokens of the default `git diff`, lockfiles are 65,813 (12.6%), collapsed deletions 71,130 (13.6%), headers 24,955 (4.8%), generated or minified files 4,821 (0.9%), context 10,048 (1.9%) and binary notices 859 (0.2%). 66% is changed lines that review keeps.
- **Context is a small part of the baseline, and review now pays for part of it.** `git diff -U1` is 1.0% smaller than `git diff` and `git diff -U0` 1.4% smaller over the corpus. `review diff` is 359,729 tokens; the changed lines and hunk headers it keeps from `git diff` are 346,152 tokens.
- **The brief is small.** `review summary` is 2,571 tokens over the corpus (99.5% smaller than every baseline), 97 to 381 per range, against 359,729 for `review diff`. `git diff \| review summary` is 2,339. In the small fix and the refactor it is 97 and 106 tokens. It names where to look, not the changed lines, so it replaces neither the diff nor the raw patch; retention is measured on `review diff` only. At `782505c` it was 2,259 tokens (2,210 piped), at `6b81099` 2,178 tokens (2,279 piped) and at `6cccaf0` 2,253.
- **The brief reports dependency, lockfile and workflow files.** In the workflows and lockfile range it lists the three workflow files as `ci file` with no findings, `package.json` (1 dependency added) and `pnpm-lock.yaml` (16 locked packages added) as `dependency file`, and prints `sensitive: 5 files (2 dependency, 3 ci)` and `secrets: none`. In the dependency upgrade range it flags a `release.yml` that is added with `id-token` write permission and three actions not pinned to a commit, plus one unpinned action in `ci.yml`, and the lockfile block lists 319 locked packages removed, 15 added and 3 changed. The dependency upgrade range prints `sensitive: 9 files (5 dependency, 3 ci, 1 governance)`. `secrets` is `none` in all 10 ranges, and `review diff` shows no `[redacted` mask.
- **Attribution is 63% overall and 83% in parsed files.** 19,738 of 31,324 changed lines sit under a named symbol. The rest are outside a symbol in a parsed file (3,935 lines) or in files without symbols (7,651 lines). Four ranges are at 24% or less (0% to 24%): 13 of 115, 99 of 109, 223 of 397 and 449 of 1,241 changed lines are in files without symbols, and in the large deletion the others are outside a symbol. At `782505c` the total was the same 63% and 83%, of 31,336 changed lines; at `6cccaf0` it was 60% and 80%, before comment lines were attributed to the symbol below them.
- **Time.** Range-form review took 169 to 850 ms per call and `git diff` 18 to 38 ms. The pipe form took 12 to 53 ms. The range form includes parsing both sides of every changed file.
- **Skip counts agree.** The skipped files found in each patch by name and marker match the counts review reports, in every range.
