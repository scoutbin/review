# Benchmark: review and a raw git diff

An AI reviewer that reads a raw `git diff` pays for context lines, headers, lockfiles, binary notices and the body of every deleted file. This report measures how much of that review removes, and checks with counts that it does not drop changed lines. It compares `review diff` and `review summary`, each on a commit range and on a patch piped from git, with `git diff` and `git diff -U0`.

The numbers were taken at review commit `6cccaf0`. `review summary` is the reviewer brief at that commit: a ranked "look at" list and aggregates, not the full fact list. An earlier run at `af6aa1e` (before the brief, complexity and the once-per-run line numbers) is kept only as a one-line comparison in the findings.

## Setup

|         |                                                                                                                                         |
| ------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| Commit  | `6cccaf0`, built with `CGO_ENABLED=0 go build` from `git archive 6cccaf0`                                                               |
| Machine | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.4, git 2.54.0                                                                       |
| Corpus  | 10 fixed ranges `A...B` in 5 local repositories, pinned by full SHA in the script (table below)                                         |
| Method  | Five runs per command. The tables show the median wall time. Tokens are ceil(bytes / 4), the rule the other scoutbin tools budget with. |
| Script  | [scripts/bench/compare.py](scripts/bench/compare.py)                                                                                    |

Re-run: build review from the commit to measure (`git archive <sha> | tar -x -C <emptydir>`, then `CGO_ENABLED=0 go build` there), then `python3 -I scripts/bench/compare.py <review-binary> [<code-root>]`. The code root holds `scoutbin/{explore,pin,syntax,digest,spine}` and `i4n` (default `~/code`). The repositories are only read, and `HOME` is redirected so no personal git or review setting applies. The run takes about 90 seconds. The script parses the text diff format (runs headed `@@ -old +new @@`, line numbers counted from the run start), so a format change needs a parser change.

The machine was not idle: the load average was 6 to 9 with an editor and a security scanner running. Treat absolute times as an upper bound.

## Method

- **Baselines.** `git diff A...B` (3 lines of context) and `git diff -U0 A...B`, the fairer one, since review also drops context.
- **Review outputs.** `review diff A...B`, `review summary A...B`, and the pipe forms `git diff A...B | review diff` and `| review summary`. The pipe forms time review alone, fed the patch git printed. The git time is in the baseline rows. The pipe form reads no repository, so it runs outside one.
- **Percentages.** Change in tokens against a baseline. Negative means review is smaller.
- **Quality** is a set of deterministic counts, with no model judging. It measures:
  - _Retention:_ the share of added lines in non-skipped files of the raw patch that appear, by path, line number and text, in the text of `review diff`. The range form is compared with `git diff --histogram -U0 --find-renames`, the flags review uses itself. The pipe form is compared with the default `git diff` it was fed. Removed lines are classified as shown, collapsed or lost.
  - _Collapsed:_ removed lines not shown because their file was deleted (`path (deleted, N lines)`) or their symbol was removed (`removed ... lines S-E`, matched on the old line range). The script checks that the line count of each deleted file matches the raw patch.
  - _Attribution:_ of the changed lines review shows, how many sit under a named symbol, how many are outside any symbol in a parsed file, and how many are in a file without symbols (documentation, JSON, YAML). From `review diff --json`.
  - _Noise:_ the bytes of the default `git diff`, split by what they hold, as tokens. Skipped files count whole (headers and content) under their reason. Headers are `diff --git`, `index`, mode, rename and `---`/`+++` lines of the kept files. Hunk headers (`@@`) and changed lines are "kept". The columns round per column, so a row can differ from its total by a token.
- **What quality does not measure.** Whether a reviewer finds more or fewer bugs with the output. Whether the symbol grouping is correct. Whether a line sits under the right symbol, only that it is shown at the right path and line. Whether the brief ranks the right things first, or whether its facts (complexity, API changes) are right. Removed lines in the pipe form are not classified. The corpus is the work of one author, mostly Go with one TypeScript repository, so the skipped reasons are lockfile, binary and generated only; no vendored file occurs.

## Corpus

| Range                  | Repository       | Shape                                     | Commits             | Files | Skipped |  Added | Removed |
| ---------------------- | ---------------- | ----------------------------------------- | ------------------- | ----: | ------: | -----: | ------: |
| small fix              | scoutbin/explore | Go, one line                              | `98548e4...d7b6b28` |     1 |       0 |      1 |       1 |
| feature with tests     | scoutbin/explore | Go, new file, spec and tests              | `edf836b...a0ac12f` |     7 |       0 |    221 |       7 |
| feature series         | scoutbin/explore | Go, three commits                         | `81f5263...7aff854` |    13 |       0 |    806 |     103 |
| refactor               | scoutbin/pin     | Go, shared code moved between engines     | `adc2424...507183a` |     3 |       0 |     36 |      48 |
| large deletion         | scoutbin/explore | Go, 90 files deleted, binary and lockfile | `509d36a...26bc4a8` |   131 |      10 |     61 |   8,900 |
| large move in          | scoutbin/syntax  | Go, 106 files added, binary               | `4743014...91324a0` |   106 |      10 |  8,989 |       2 |
| multi-language import  | scoutbin/digest  | Go, Java, C#, Python, Node, lockfiles     | `55057e5...a8d6b10` |   256 |       9 | 20,088 |       5 |
| dependency upgrade     | i4n              | TypeScript, lockfile                      | `b408f70...f91f787` |    22 |       1 |  1,141 |   4,541 |
| feature                | i4n              | TypeScript                                | `f91f787...0d6c7a5` |    22 |       1 |    784 |     909 |
| workflows and lockfile | scoutbin/spine   | YAML, JSON, Go, pnpm lockfile             | `601985a...80e5dac` |    11 |       1 |    286 |      13 |

## Output size and time

| Command                      |     Bytes |  Lines |  Tokens | Median ms |
| ---------------------------- | --------: | -----: | ------: | --------: |
| **small fix**                |           |        |         |           |
| `git diff`                   |       681 |     13 |     171 |        15 |
| `git diff -U0`               |       415 |      7 |     104 |        15 |
| `review diff`                |       349 |      7 |      88 |       189 |
| `review summary`             |       272 |      7 |      68 |       176 |
| `git diff \| review diff`    |       338 |      6 |      85 |        11 |
| `git diff \| review summary` |       278 |      7 |      70 |        11 |
| **feature with tests**       |           |        |         |           |
| `git diff`                   |    22,252 |    370 |   5,563 |        19 |
| `git diff -U0`               |    14,010 |    275 |   3,503 |        17 |
| `review diff`                |    13,917 |    280 |   3,480 |       164 |
| `review summary`             |     1,277 |     19 |     320 |       167 |
| `git diff \| review diff`    |    13,068 |    255 |   3,267 |        10 |
| `git diff \| review summary` |       885 |     14 |     222 |        10 |
| **feature series**           |           |        |         |           |
| `git diff`                   |    44,591 |  1,281 |  11,148 |        15 |
| `git diff -U0`               |    37,874 |  1,027 |   9,469 |        16 |
| `review diff`                |    38,531 |  1,119 |   9,633 |       195 |
| `review summary`             |       955 |     18 |     239 |       186 |
| `git diff \| review diff`    |    35,100 |    986 |   8,775 |        11 |
| `git diff \| review summary` |       973 |     16 |     244 |         9 |
| **refactor**                 |           |        |         |           |
| `git diff`                   |     2,933 |    112 |     734 |        15 |
| `git diff -U0`               |     2,531 |    100 |     633 |        15 |
| `review diff`                |     1,480 |     54 |     370 |       141 |
| `review summary`             |       309 |      8 |      78 |       134 |
| `git diff \| review diff`    |     2,164 |     92 |     541 |        11 |
| `git diff \| review summary` |       550 |     10 |     138 |         9 |
| **large deletion**           |           |        |         |           |
| `git diff`                   |   305,194 |  9,964 |  76,299 |        28 |
| `git diff -U0`               |   298,303 |  9,732 |  74,576 |        28 |
| `review diff`                |    12,898 |    304 |   3,225 |       449 |
| `review summary`             |       629 |     13 |     158 |       499 |
| `git diff \| review diff`    |    12,521 |    304 |   3,131 |        15 |
| `git diff \| review summary` |       818 |     18 |     205 |        13 |
| **large move in**            |           |        |         |           |
| `git diff`                   |   290,280 |  9,616 |  72,570 |        31 |
| `git diff -U0`               |   289,974 |  9,606 |  72,494 |        31 |
| `review diff`                |   275,301 |  9,181 |  68,826 |       377 |
| `review summary`             |     1,107 |     19 |     277 |       359 |
| `git diff \| review diff`    |   275,301 |  9,181 |  68,826 |        16 |
| `git diff \| review summary` |       749 |     17 |     188 |        14 |
| **multi-language import**    |           |        |         |           |
| `git diff`                   | 1,072,270 | 21,668 | 268,068 |        26 |
| `git diff -U0`               | 1,070,995 | 21,628 | 267,749 |        25 |
| `review diff`                |   948,328 | 19,846 | 237,082 |       592 |
| `review summary`             |     1,335 |     19 |     334 |       597 |
| `git diff \| review diff`    |   945,929 | 19,763 | 236,483 |        28 |
| `git diff \| review summary` |     1,096 |     17 |     274 |        25 |
| **dependency upgrade**       |           |        |         |           |
| `git diff`                   |   264,825 |  7,426 |  66,207 |        20 |
| `git diff -U0`               |   262,067 |  6,646 |  65,517 |        25 |
| `review diff`                |    21,612 |    517 |   5,403 |       251 |
| `review summary`             |     1,072 |     20 |     268 |       254 |
| `git diff \| review diff`    |    20,398 |    513 |   5,100 |        13 |
| `git diff \| review summary` |     1,194 |     18 |     299 |        13 |
| **feature**                  |           |        |         |           |
| `git diff`                   |    75,698 |  2,064 |  18,925 |        20 |
| `git diff -U0`               |    75,980 |  1,838 |  18,995 |        19 |
| `review diff`                |    61,085 |  1,432 |  15,272 |       352 |
| `review summary`             |     1,129 |     20 |     283 |       339 |
| `git diff \| review diff`    |    59,911 |  1,416 |  14,978 |        13 |
| `git diff \| review summary` |     1,186 |     18 |     297 |        10 |
| **workflows and lockfile**   |           |        |         |           |
| `git diff`                   |    16,379 |    442 |   4,095 |        16 |
| `git diff -U0`               |    13,168 |    369 |   3,292 |        16 |
| `review diff`                |     6,723 |    150 |   1,681 |       183 |
| `review summary`             |       912 |     17 |     228 |       267 |
| `git diff \| review diff`    |     6,661 |    149 |   1,666 |        11 |
| `git diff \| review summary` |     1,228 |     16 |     307 |        10 |

## Tokens and reduction

| Range                  |    git diff | git diff -U0 | review diff | review summary |   pipe diff | pipe summary |
| ---------------------- | ----------: | -----------: | ----------: | -------------: | ----------: | -----------: |
| small fix              |         171 |          104 |          88 |             68 |          85 |           70 |
| feature with tests     |       5,563 |        3,503 |       3,480 |            320 |       3,267 |          222 |
| feature series         |      11,148 |        9,469 |       9,633 |            239 |       8,775 |          244 |
| refactor               |         734 |          633 |         370 |             78 |         541 |          138 |
| large deletion         |      76,299 |       74,576 |       3,225 |            158 |       3,131 |          205 |
| large move in          |      72,570 |       72,494 |      68,826 |            277 |      68,826 |          188 |
| multi-language import  |     268,068 |      267,749 |     237,082 |            334 |     236,483 |          274 |
| dependency upgrade     |      66,207 |       65,517 |       5,403 |            268 |       5,100 |          299 |
| feature                |      18,925 |       18,995 |      15,272 |            283 |      14,978 |          297 |
| workflows and lockfile |       4,095 |        3,292 |       1,681 |            228 |       1,666 |          307 |
| **Total**              | **523,780** |  **516,332** | **345,060** |      **2,253** | **342,852** |    **2,244** |

Change in tokens against `git diff`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -48.5% |         -60.2% |     -50.3% |       -59.1% |
| feature with tests     |      -37.4% |         -94.2% |     -41.3% |       -96.0% |
| feature series         |      -13.6% |         -97.9% |     -21.3% |       -97.8% |
| refactor               |      -49.6% |         -89.4% |     -26.3% |       -81.2% |
| large deletion         |      -95.8% |         -99.8% |     -95.9% |       -99.7% |
| large move in          |       -5.2% |         -99.6% |      -5.2% |       -99.7% |
| multi-language import  |      -11.6% |         -99.9% |     -11.8% |       -99.9% |
| dependency upgrade     |      -91.8% |         -99.6% |     -92.3% |       -99.5% |
| feature                |      -19.3% |         -98.5% |     -20.9% |       -98.4% |
| workflows and lockfile |      -58.9% |         -94.4% |     -59.3% |       -92.5% |
| **Total**              |  **-34.1%** |     **-99.6%** | **-34.5%** |   **-99.6%** |

Change in tokens against `git diff -U0`; negative is smaller.

| Range                  | review diff | review summary |  pipe diff | pipe summary |
| ---------------------- | ----------: | -------------: | ---------: | -----------: |
| small fix              |      -15.4% |         -34.6% |     -18.3% |       -32.7% |
| feature with tests     |       -0.7% |         -90.9% |      -6.7% |       -93.7% |
| feature series         |       +1.7% |         -97.5% |      -7.3% |       -97.4% |
| refactor               |      -41.5% |         -87.7% |     -14.5% |       -78.2% |
| large deletion         |      -95.7% |         -99.8% |     -95.8% |       -99.7% |
| large move in          |       -5.1% |         -99.6% |      -5.1% |       -99.7% |
| multi-language import  |      -11.5% |         -99.9% |     -11.7% |       -99.9% |
| dependency upgrade     |      -91.8% |         -99.6% |     -92.2% |       -99.5% |
| feature                |      -19.6% |         -98.5% |     -21.1% |       -98.4% |
| workflows and lockfile |      -48.9% |         -93.1% |     -49.4% |       -90.7% |
| **Total**              |  **-33.2%** |     **-99.6%** | **-33.6%** |   **-99.6%** |

Total median ms: git diff 205, git diff -U0 207, review diff 2,893, review summary 2,978, git diff \| review diff 139, git diff \| review summary 125

## Retention and collapsed lines

| Range                  | Added lines | Retained (diff) | Retained (pipe) | Removed lines | Shown | Collapsed, file deleted | Collapsed, symbol removed | Collapsed share | Lost |
| ---------------------- | ----------: | --------------: | --------------: | ------------: | ----: | ----------------------: | ------------------------: | --------------: | ---: |
| small fix              |           1 |          100.0% |          100.0% |             1 |     1 |                       0 |                         0 |              0% |    0 |
| feature with tests     |         221 |          100.0% |          100.0% |             7 |     7 |                       0 |                         0 |              0% |    0 |
| feature series         |         806 |          100.0% |          100.0% |           103 |    60 |                       0 |                        43 |             42% |    0 |
| refactor               |          36 |          100.0% |          100.0% |            48 |     4 |                       0 |                        44 |             92% |    0 |
| large deletion         |          59 |          100.0% |          100.0% |          8900 |    56 |                    8844 |                         0 |             99% |    0 |
| large move in          |        8985 |          100.0% |          100.0% |             2 |     2 |                       0 |                         0 |              0% |    0 |
| multi-language import  |       19257 |          100.0% |          100.0% |             5 |     5 |                       0 |                         0 |              0% |    0 |
| dependency upgrade     |         233 |          100.0% |          100.0% |           237 |   145 |                      92 |                         0 |             39% |    0 |
| feature                |         780 |          100.0% |          100.0% |           905 |   461 |                     341 |                       103 |             49% |    0 |
| workflows and lockfile |         104 |          100.0% |          100.0% |            13 |    13 |                       0 |                         0 |              0% |    0 |
| **Total**              |       30482 |      **100.0%** |      **100.0%** |         10221 |   754 |                    9277 |                       190 |         **93%** |    0 |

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
| feature with tests     |                 228 |               167 |                            38 |                   23 |             73% |                      81% |            0 |
| feature series         |                 866 |               710 |                           156 |                    0 |             82% |                      82% |            0 |
| refactor               |                  40 |                22 |                            18 |                    0 |             55% |                      55% |            0 |
| large deletion         |                 115 |                 0 |                           102 |                   13 |              0% |                       0% |            0 |
| large move in          |                8987 |              4987 |                          1466 |                 2534 |             55% |                      77% |            0 |
| multi-language import  |               19262 |             12696 |                          2338 |                 4228 |             66% |                      84% |            0 |
| dependency upgrade     |                 401 |                20 |                           158 |                  223 |              5% |                      11% |            0 |
| feature                |                1241 |               291 |                           501 |                  449 |             23% |                      37% |            0 |
| workflows and lockfile |                 117 |                 5 |                             5 |                  107 |              4% |                      50% |            0 |
| **Total**              |               31259 |             18900 |                          4782 |                 7577 |         **60%** |                  **80%** |            0 |

## Where the tokens of `git diff` go

| Range                  |    git diff |    Context |    Headers |   Lockfile | Generated or minified | Vendored |  Binary | Collapsed deletions |        Kept | review diff |
| ---------------------- | ----------: | ---------: | ---------: | ---------: | --------------------: | -------: | ------: | ------------------: | ----------: | ----------: |
| small fix              |         171 |         66 |         38 |          0 |                     0 |        0 |       0 |                   0 |          68 |          88 |
| feature with tests     |       5,563 |      2,085 |        259 |          0 |                     0 |        0 |       0 |                   0 |       3,220 |       3,480 |
| feature series         |      11,148 |      2,055 |        482 |          0 |                     0 |        0 |       0 |                 234 |       8,378 |       9,633 |
| refactor               |         734 |        101 |        126 |          0 |                     0 |        0 |       0 |                 282 |         226 |         370 |
| large deletion         |      76,299 |      1,842 |      5,165 |        203 |                     0 |        0 |     465 |              66,599 |       2,027 |       3,225 |
| large move in          |      72,570 |         75 |      3,933 |        113 |                     0 |        0 |     395 |                   0 |      68,055 |      68,826 |
| multi-language import  |     268,068 |        369 |     13,003 |      5,309 |                15,830 |        0 |       0 |                   0 |     233,559 |     237,082 |
| dependency upgrade     |      66,207 |      1,414 |        775 |     58,620 |                     0 |        0 |       0 |                 685 |       4,714 |       5,403 |
| feature                |      18,925 |      1,225 |        707 |        229 |                     0 |        0 |       0 |               3,187 |      13,579 |      15,272 |
| workflows and lockfile |       4,095 |        820 |        353 |      1,341 |                     0 |        0 |       0 |                   0 |       1,583 |       1,681 |
| **Total**              | **523,780** | **10,048** | **24,837** | **65,813** |            **15,830** |    **0** | **859** |          **70,986** | **335,405** | **345,060** |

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
- **`review diff` is 34.1% smaller than `git diff` and 33.2% smaller than `git diff -U0`** over the corpus (345,060 against 523,780 and 516,332 tokens). The pipe diff is 34.5% and 33.6% smaller. Before and after the line-number format change, at `af6aa1e` and `6cccaf0`: `review diff` was 17% smaller than `git diff` (432,544 tokens) and is now 34.1% smaller; the 106-file move-in went from +29% to -5.2%.
- **One range is still larger than `git diff -U0`.** The three-commit feature series is +1.7% (9,633 against 9,469 tokens); it is 13.6% smaller than `git diff`. No range is larger than `git diff`, and no pipe diff is larger than either baseline.
- **The saving is uneven.** Large deletion (-95.8%), dependency upgrade (-91.8%) and workflows with a lockfile (-58.9%) account for most of it. Feature with tests, the two added-file ranges and the TypeScript feature are 0.7% to 19.6% smaller than `git diff -U0`; the feature series is 1.7% larger.
- **Collapsing and skipping carry the saving.** Of 10,221 removed lines in non-skipped files, 9,467 (93%) were collapsed: 9,277 under 95 deleted files and 190 under 26 removed symbols in three ranges. Of the 523,780 tokens of the default `git diff`, lockfiles are 65,813 (12.6%), collapsed deletions 70,986 (13.6%), headers 24,837 (4.7%), generated or minified files 15,830 (3.0%), context 10,048 (1.9%) and binary notices 859 (0.2%). 64% is changed lines that review keeps.
- **Context is a small part of the baseline.** `git diff -U0` is 1.4% smaller than `git diff` over the corpus, so the choice of baseline changes the total by about one point.
- **The brief is small.** `review summary` is 2,253 tokens over the corpus (99.6% smaller than either baseline), 68 to 334 per range, against 345,060 for `review diff`. `git diff \| review summary` is 2,244. In the small fix and the refactor it is 68 and 78 tokens. It names where to look, not the changed lines, so it replaces neither the diff nor the raw patch; retention is measured on `review diff` only.
- **Attribution is 60% overall and 80% in parsed files.** 18,900 of 31,259 changed lines sit under a named symbol. The rest are outside a symbol in a parsed file (4,782 lines) or in files without symbols (7,577 lines). The three lowest ranges (4% to 23%) have 107 of 117, 223 of 401 and 449 of 1,241 changed lines in files without symbols.
- **Time.** Range-form review took 135 to 710 ms per call and `git diff` 14 to 30 ms. The pipe form took 10 to 29 ms. The range form includes parsing both sides of every changed file.
- **Skip counts agree.** The skipped files found in each patch by name and marker match the counts review reports, in every range.
