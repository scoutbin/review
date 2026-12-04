# Benchmark: review and a raw git diff

An AI reviewer that reads a raw `git diff` pays for context lines, headers, lockfiles, binary notices and the body of every deleted file. This report measures how much of that review removes, and checks with counts that it does not drop changed lines. It compares `review diff` and `review summary`, each on a commit range and on a patch piped from git, with `git diff`, `git diff -U1` and `git diff -U0`.

The numbers were taken at review commit `782505c`. `review diff` shows one unchanged line above and below each run of changed lines, as `git diff -U1` does. `review summary` is the reviewer brief at that commit: a ranked "look at" list and aggregates, including the sensitive-file, dependency, workflow and credential facts, not the full fact list. Earlier runs are kept only as a one-line comparison in the findings: `6b81099` (before the sensitive-file, dependency, workflow and credential facts in the brief), `af6aa1e` (before the brief, complexity and the once-per-run line numbers) and `6cccaf0` (before the context lines).

## Setup

|         |                                                                                                                                         |
| ------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| Commit  | `782505c`, built with `CGO_ENABLED=0 go build` from `git archive 782505c`                                                               |
| Machine | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.4, git 2.54.0                                                                       |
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
  - _Collapsed:_ removed lines not shown because their file was deleted (`path (deleted, N lines)`) or their symbol was removed (`removed ... lines S-E`, matched on the old line range). The script checks that the line count of each deleted file matches the raw patch.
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
| `git diff`                   |       681 |     13 |     171 |        17 |
| `git diff -U1`               |       498 |      9 |     125 |        16 |
| `git diff -U0`               |       415 |      7 |     104 |        16 |
| `review diff`                |       432 |      9 |     108 |       179 |
| `review summary`             |       302 |      9 |      76 |       198 |
| `git diff \| review diff`    |       421 |      8 |     106 |        12 |
| `git diff \| review summary` |       308 |      9 |      77 |        12 |
| **feature with tests**       |           |        |         |           |
| `git diff`                   |    22,252 |    370 |   5,563 |        23 |
| `git diff -U1`               |    18,783 |    308 |   4,696 |        26 |
| `git diff -U0`               |    14,010 |    275 |   3,503 |        22 |
| `review diff`                |    18,797 |    316 |   4,700 |       191 |
| `review summary`             |       975 |     17 |     244 |       178 |
| `git diff \| review diff`    |    17,937 |    288 |   4,485 |        13 |
| `git diff \| review summary` |       915 |     16 |     229 |        12 |
| **feature series**           |           |        |         |           |
| `git diff`                   |    44,591 |  1,281 |  11,148 |        17 |
| `git diff -U1`               |    40,504 |  1,123 |  10,126 |        18 |
| `git diff -U0`               |    37,874 |  1,027 |   9,469 |        16 |
| `review diff`                |    41,269 |  1,194 |  10,318 |       218 |
| `review summary`             |       648 |     13 |     162 |       234 |
| `git diff \| review diff`    |    38,573 |  1,082 |   9,644 |        13 |
| `git diff \| review summary` |     1,003 |     18 |     251 |        12 |
| **refactor**                 |           |        |         |           |
| `git diff`                   |     2,933 |    112 |     734 |        17 |
| `git diff -U1`               |     2,652 |    104 |     663 |        16 |
| `git diff -U0`               |     2,531 |    100 |     633 |        18 |
| `review diff`                |     1,611 |     56 |     403 |       154 |
| `review summary`             |       339 |     10 |      85 |       150 |
| `git diff \| review diff`    |     2,299 |     96 |     575 |        12 |
| `git diff \| review summary` |       580 |     12 |     145 |        11 |
| **large deletion**           |           |        |         |           |
| `git diff`                   |   305,194 |  9,964 |  76,299 |        29 |
| `git diff -U1`               |   301,674 |  9,827 |  75,419 |        29 |
| `git diff -U0`               |   298,303 |  9,732 |  74,576 |        28 |
| `review diff`                |    16,828 |    407 |   4,207 |       494 |
| `review summary`             |       666 |     15 |     167 |       478 |
| `git diff \| review diff`    |    16,712 |    407 |   4,178 |        17 |
| `git diff \| review summary` |       878 |     20 |     220 |        26 |
| **large move in**            |           |        |         |           |
| `git diff`                   |   290,280 |  9,616 |  72,570 |        32 |
| `git diff -U1`               |   290,004 |  9,610 |  72,501 |        31 |
| `git diff -U0`               |   289,974 |  9,606 |  72,494 |        32 |
| `review diff`                |   275,718 |  9,195 |  68,930 |       446 |
| `review summary`             |     1,226 |     21 |     307 |       460 |
| `git diff \| review diff`    |   275,718 |  9,195 |  68,930 |        22 |
| `git diff \| review summary` |       908 |     19 |     227 |        18 |
| **multi-language import**    |           |        |         |           |
| `git diff`                   | 1,072,270 | 21,668 | 268,068 |        29 |
| `git diff -U1`               | 1,071,082 | 21,642 | 267,771 |        29 |
| `git diff -U0`               | 1,070,995 | 21,628 | 267,749 |        29 |
| `review diff`                |   992,565 | 19,953 | 248,142 |       724 |
| `review summary`             |     1,156 |     21 |     289 |       730 |
| `git diff \| review diff`    |   990,197 | 19,870 | 247,550 |        39 |
| `git diff \| review summary` |       929 |     19 |     233 |        33 |
| **dependency upgrade**       |           |        |         |           |
| `git diff`                   |   264,825 |  7,426 |  66,207 |        22 |
| `git diff -U1`               |   260,853 |  7,170 |  65,214 |        22 |
| `git diff -U0`               |   262,067 |  6,646 |  65,517 |        23 |
| `review diff`                |    23,195 |    614 |   5,799 |       272 |
| `review summary`             |     1,432 |     22 |     358 |       277 |
| `git diff \| review diff`    |    23,019 |    610 |   5,755 |        17 |
| `git diff \| review summary` |     1,024 |     20 |     256 |        18 |
| **feature**                  |           |        |         |           |
| `git diff`                   |    75,698 |  2,064 |  18,925 |        20 |
| `git diff -U1`               |    73,249 |  1,946 |  18,313 |        21 |
| `git diff -U0`               |    75,980 |  1,838 |  18,995 |        21 |
| `review diff`                |    61,403 |  1,543 |  15,351 |       321 |
| `review summary`             |     1,240 |     22 |     310 |       379 |
| `git diff \| review diff`    |    60,824 |  1,517 |  15,206 |        14 |
| `git diff \| review summary` |       965 |     20 |     242 |        14 |
| **workflows and lockfile**   |           |        |         |           |
| `git diff`                   |    16,379 |    442 |   4,095 |        18 |
| `git diff -U1`               |    14,192 |    397 |   3,548 |        19 |
| `git diff -U0`               |    13,168 |    369 |   3,292 |        18 |
| `review diff`                |     7,823 |    179 |   1,956 |       196 |
| `review summary`             |     1,041 |     20 |     261 |       198 |
| `git diff \| review diff`    |     7,779 |    178 |   1,945 |        13 |
| `git diff \| review summary` |     1,319 |     19 |     330 |        12 |

## Tokens and reduction

| Range                  |    git diff | git diff -U1 | git diff -U0 | review diff | review summary |   pipe diff | pipe summary |
| ---------------------- | ----------: | -----------: | -----------: | ----------: | -------------: | ----------: | -----------: |
| small fix              |         171 |          125 |          104 |         108 |             76 |         106 |           77 |
| feature with tests     |       5,563 |        4,696 |        3,503 |       4,700 |            244 |       4,485 |          229 |
| feature series         |      11,148 |       10,126 |        9,469 |      10,318 |            162 |       9,644 |          251 |
| refactor               |         734 |          663 |          633 |         403 |             85 |         575 |          145 |
| large deletion         |      76,299 |       75,419 |       74,576 |       4,207 |            167 |       4,178 |          220 |
| large move in          |      72,570 |       72,501 |       72,494 |      68,930 |            307 |      68,930 |          227 |
| multi-language import  |     268,068 |      267,771 |      267,749 |     248,142 |            289 |     247,550 |          233 |
| dependency upgrade     |      66,207 |       65,214 |       65,517 |       5,799 |            358 |       5,755 |          256 |
| feature                |      18,925 |       18,313 |       18,995 |      15,351 |            310 |      15,206 |          242 |
| workflows and lockfile |       4,095 |        3,548 |        3,292 |       1,956 |            261 |       1,945 |          330 |
| **Total**              | **523,780** |  **518,376** |  **516,332** | **359,914** |      **2,259** | **358,374** |    **2,210** |

Change in tokens against `git diff`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -36.8% |         -55.6% |     -38.0% |       -55.0% |
| feature with tests     |      -15.5% |         -95.6% |     -19.4% |       -95.9% |
| feature series         |       -7.4% |         -98.5% |     -13.5% |       -97.7% |
| refactor               |      -45.1% |         -88.4% |     -21.7% |       -80.2% |
| large deletion         |      -94.5% |         -99.8% |     -94.5% |       -99.7% |
| large move in          |       -5.0% |         -99.6% |      -5.0% |       -99.7% |
| multi-language import  |       -7.4% |         -99.9% |      -7.7% |       -99.9% |
| dependency upgrade     |      -91.2% |         -99.5% |     -91.3% |       -99.6% |
| feature                |      -18.9% |         -98.4% |     -19.7% |       -98.7% |
| workflows and lockfile |      -52.2% |         -93.6% |     -52.5% |       -91.9% |
| **Total**              |  **-31.3%** |     **-99.6%** | **-31.6%** |   **-99.6%** |

Change in tokens against `git diff -U1`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -13.6% |         -39.2% |     -15.2% |       -38.4% |
| feature with tests     |       +0.1% |         -94.8% |      -4.5% |       -95.1% |
| feature series         |       +1.9% |         -98.4% |      -4.8% |       -97.5% |
| refactor               |      -39.2% |         -87.2% |     -13.3% |       -78.1% |
| large deletion         |      -94.4% |         -99.8% |     -94.5% |       -99.7% |
| large move in          |       -4.9% |         -99.6% |      -4.9% |       -99.7% |
| multi-language import  |       -7.3% |         -99.9% |      -7.6% |       -99.9% |
| dependency upgrade     |      -91.1% |         -99.5% |     -91.2% |       -99.6% |
| feature                |      -16.2% |         -98.3% |     -17.0% |       -98.7% |
| workflows and lockfile |      -44.9% |         -92.6% |     -45.2% |       -90.7% |
| **Total**              |  **-30.6%** |     **-99.6%** | **-30.9%** |   **-99.6%** |

Change in tokens against `git diff -U0`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |       +3.8% |         -26.9% |      +1.9% |       -26.0% |
| feature with tests     |      +34.2% |         -93.0% |     +28.0% |       -93.5% |
| feature series         |       +9.0% |         -98.3% |      +1.8% |       -97.3% |
| refactor               |      -36.3% |         -86.6% |      -9.2% |       -77.1% |
| large deletion         |      -94.4% |         -99.8% |     -94.4% |       -99.7% |
| large move in          |       -4.9% |         -99.6% |      -4.9% |       -99.7% |
| multi-language import  |       -7.3% |         -99.9% |      -7.5% |       -99.9% |
| dependency upgrade     |      -91.1% |         -99.5% |     -91.2% |       -99.6% |
| feature                |      -19.2% |         -98.4% |     -19.9% |       -98.7% |
| workflows and lockfile |      -40.6% |         -92.1% |     -40.9% |       -90.0% |
| **Total**              |  **-30.3%** |     **-99.6%** | **-30.6%** |   **-99.6%** |

Total median ms: git diff 226, git diff -U1 226, git diff -U0 222, review diff 3,196, review summary 3,282, git diff \| review diff 173, git diff \| review summary 168

## Retention and collapsed lines

| Range                  | Added lines | Retained (diff) | Retained (pipe) | Removed lines | Shown | Collapsed, file deleted | Collapsed, symbol removed | Collapsed share | Lost |
| ---------------------- | ----------: | --------------: | --------------: | ------------: | ----: | ----------------------: | ------------------------: | --------------: | ---: |
| small fix              |           1 |          100.0% |          100.0% |             1 |     1 |                       0 |                         0 |              0% |    0 |
| feature with tests     |         221 |          100.0% |          100.0% |             7 |     7 |                       0 |                         0 |              0% |    0 |
| feature series         |         806 |          100.0% |          100.0% |           103 |    55 |                       0 |                        48 |             47% |    0 |
| refactor               |          36 |          100.0% |          100.0% |            48 |     4 |                       0 |                        44 |             92% |    0 |
| large deletion         |          59 |          100.0% |          100.0% |          8900 |    56 |                    8844 |                         0 |             99% |    0 |
| large move in          |        8985 |          100.0% |          100.0% |             2 |     2 |                       0 |                         0 |              0% |    0 |
| multi-language import  |       19339 |          100.0% |          100.0% |             5 |     5 |                       0 |                         0 |              0% |    0 |
| dependency upgrade     |         233 |          100.0% |          100.0% |           237 |   145 |                      92 |                         0 |             39% |    0 |
| feature                |         780 |          100.0% |          100.0% |           905 |   461 |                     341 |                       103 |             49% |    0 |
| workflows and lockfile |         104 |          100.0% |          100.0% |            13 |    13 |                       0 |                         0 |              0% |    0 |
| **Total**              |       30564 |      **100.0%** |      **100.0%** |         10221 |   749 |                    9277 |                       195 |         **93%** |    0 |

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

| Range                  | Changed lines shown | In a named symbol | Outside a symbol, parsed file | File without symbols | Attributed, all | Attributed, parsed files | Listed twice |
| ---------------------- | ------------------: | ----------------: | ----------------------------: | -------------------: | --------------: | -----------------------: | -----------: |
| small fix              |                   2 |                 2 |                             0 |                    0 |            100% |                     100% |            0 |
| feature with tests     |                 228 |               181 |                            24 |                   23 |             79% |                      88% |            0 |
| feature series         |                 861 |               788 |                            73 |                    0 |             92% |                      92% |            0 |
| refactor               |                  40 |                22 |                            18 |                    0 |             55% |                      55% |            0 |
| large deletion         |                 115 |                 0 |                           102 |                   13 |              0% |                       0% |            0 |
| large move in          |                8987 |              5337 |                          1116 |                 2534 |             59% |                      83% |            0 |
| multi-language import  |               19344 |             13095 |                          1939 |                 4310 |             68% |                      87% |            0 |
| dependency upgrade     |                 401 |                20 |                           158 |                  223 |              5% |                      11% |            0 |
| feature                |                1241 |               292 |                           500 |                  449 |             24% |                      37% |            0 |
| workflows and lockfile |                 117 |                 5 |                             5 |                  107 |              4% |                      50% |            0 |
| **Total**              |               31336 |             19742 |                          3935 |                 7659 |         **63%** |                  **83%** |            0 |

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
| dependency upgrade     |      66,207 |      1,414 |        775 |     58,620 |                     0 |        0 |       0 |                 685 |       4,714 |       5,799 |
| feature                |      18,925 |      1,225 |        707 |        229 |                     0 |        0 |       0 |               3,187 |      13,579 |      15,351 |
| workflows and lockfile |       4,095 |        820 |        353 |      1,341 |                     0 |        0 |       0 |                   0 |       1,583 |       1,956 |
| **Total**              | **523,780** | **10,048** | **24,955** | **65,813** |             **4,821** |    **0** | **859** |          **71,067** | **346,215** | **359,914** |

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

- **Retention is 100%.** All 30,564 added lines in non-skipped files appear in `review diff`, in the range form and in the pipe form, in every range. No removed line was lost: each was shown or collapsed under a named file or symbol. The script prints a `LOSS` line for any missing line; there are none.
- **`review diff` is 31.3% smaller than `git diff`, 30.6% smaller than `git diff -U1` and 30.3% smaller than `git diff -U0`** over the corpus (359,914 against 523,780, 518,376 and 516,332 tokens). The pipe diff is 31.6%, 30.9% and 30.6% smaller (358,374). Earlier runs of `review diff` were 17% smaller than `git diff` at `af6aa1e` (432,544 tokens) and 34.1% smaller at `6cccaf0` (345,060 tokens, before it showed context). Of the 14,854 tokens it grew since `6cccaf0`, 11,060 are in the multi-language import, where two generated files are no longer skipped (237,082 to 248,142 tokens). Most of the rest is in ranges that gained context lines, such as the feature with tests (+1,220) and the large deletion (+982).
- **Two ranges are as large as or larger than `git diff -U1`.** The three-commit feature series is +1.9% (10,318 against 10,126 tokens) and the feature with tests is +0.1% (4,700 against 4,696). Against `git diff -U0`, which has no context, three ranges are larger: the feature with tests +34.2%, the feature series +9.0% and the small fix +3.8%. No range is larger than `git diff`, and no pipe diff is larger than `git diff` or `git diff -U1`.
- **The saving is uneven.** Large deletion (-94.5%), dependency upgrade (-91.2%) and workflows with a lockfile (-52.2%) account for most of it. Against `git diff -U1`, the feature with tests, the two added-file ranges, the multi-language import and the TypeScript feature are 0.1% larger to 16.2% smaller; the feature series is 1.9% larger.
- **Collapsing and skipping carry the saving.** Of 10,221 removed lines in non-skipped files, 9,472 (93%) were collapsed: 9,277 under 95 deleted files and 195 under 26 removed symbols in three ranges. Of the 523,780 tokens of the default `git diff`, lockfiles are 65,813 (12.6%), collapsed deletions 71,067 (13.6%), headers 24,955 (4.8%), generated or minified files 4,821 (0.9%), context 10,048 (1.9%) and binary notices 859 (0.2%). 66% is changed lines that review keeps.
- **Context is a small part of the baseline, and review now pays for part of it.** `git diff -U1` is 1.0% smaller than `git diff` and `git diff -U0` 1.4% smaller over the corpus. `review diff` is 359,914 tokens; the changed lines and hunk headers it keeps from `git diff` are 346,215 tokens.
- **The brief is small.** `review summary` is 2,259 tokens over the corpus (99.6% smaller than every baseline), 76 to 358 per range, against 359,914 for `review diff`. `git diff \| review summary` is 2,210. In the small fix and the refactor it is 76 and 85 tokens. It names where to look, not the changed lines, so it replaces neither the diff nor the raw patch; retention is measured on `review diff` only. At `6b81099` it was 2,178 tokens (2,279 piped) and at `6cccaf0` 2,253.
- **The brief reports dependency, lockfile and workflow files.** In the workflows and lockfile range it lists the three workflow files as `ci file` with no findings, `package.json` (1 dependency added) and `pnpm-lock.yaml` (16 locked packages added) as `dependency file`, and prints `sensitive: 5 files (2 dependency, 3 ci)` and `secrets: none`. In the dependency upgrade range it flags a `release.yml` that is added with `id-token` write permission and three actions not pinned to a commit, plus one unpinned action in `ci.yml`, and the lockfile block lists 319 locked packages removed, 15 added and 3 changed. The dependency upgrade range prints `sensitive: 9 files (5 dependency, 3 ci, 1 governance)`. `secrets` is `none` in all 10 ranges, and `review diff` shows no `[redacted` mask.
- **Attribution is 63% overall and 83% in parsed files.** 19,742 of 31,336 changed lines sit under a named symbol. The rest are outside a symbol in a parsed file (3,935 lines) or in files without symbols (7,659 lines). Four ranges are at 24% or less (0% to 24%): 13 of 115, 107 of 117, 223 of 401 and 449 of 1,241 changed lines are in files without symbols, and in the large deletion the others are outside a symbol. At `6cccaf0` the total was 60% and 80%, before comment lines were attributed to the symbol below them.
- **Time.** Range-form review took 150 to 730 ms per call and `git diff` 16 to 32 ms. The pipe form took 11 to 39 ms. The range form includes parsing both sides of every changed file.
- **Skip counts agree.** The skipped files found in each patch by name and marker match the counts review reports, in every range.
