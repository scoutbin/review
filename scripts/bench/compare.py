"""Compare review with a raw git diff on a fixed corpus of commit ranges.

usage: python3 -I scripts/bench/compare.py <review-binary> [<code-root>]

<code-root> is the directory that holds the corpus repositories (default
~/code): scoutbin/{explore,pin,syntax,digest,spine} and i4n. The repositories
are only read.

Each command runs five times; the median wall time is reported with the size of
its stdout. Tokens are ceil(bytes / 4), the rule the other scoutbin tools
budget with. The pipe forms time review alone, fed the patch git printed; the
git time is in the baseline rows. Quality is measured on one run of each form
with no model in the loop: every number is a count over the raw patch and the
review output. HOME is redirected so no user git or review setting applies.
"""

import io
import json
import os
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from collections import Counter

RV = os.path.abspath(sys.argv[1])
CODE = os.path.abspath(os.path.expanduser(sys.argv[2] if len(sys.argv) > 2 else "~/code"))
HOME = tempfile.mkdtemp(prefix="review-bench-")
ENV = dict(os.environ, HOME=HOME, XDG_CACHE_HOME=os.path.join(HOME, "cache"),
           GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)
RUNS = 5

# name, repository under CODE, base, head, shape. The range is base...head.
CORPUS = [
    ("small fix", "scoutbin/explore", "98548e4a6f7af8d66ec97e1225f623bb5894a5b9", "d7b6b289ae05a73b6a30361213f17cd8d58dc15a",
     "Go, one line"),
    ("feature with tests", "scoutbin/explore", "edf836bff433055e80ac4871bb2f5327574abaab", "a0ac12f0bc41a5f98aaf9278dd4a693e5c051204",
     "Go, new file, spec and tests"),
    ("feature series", "scoutbin/explore", "81f52638703e5ac4db4a2c684ed67ee05e3bc2a1", "7aff854e87d06ae090242b2dd671e7fd426f6125",
     "Go, three commits"),
    ("refactor", "scoutbin/pin", "adc24247194b59d0d2e2350c3f5600c0bd6fca90", "507183a4864a3ffdfd4bcb46397c7e78d55f28e7",
     "Go, shared code moved between engines"),
    ("large deletion", "scoutbin/explore", "509d36aefad2fc36e04f2ea5ba69df86fa461dce", "26bc4a874ba9bbf92135f351961e298125803749",
     "Go, 90 files deleted, binary and lockfile"),
    ("large move in", "scoutbin/syntax", "4743014f35f96f406a0006345b4e8b0d9dedd603", "91324a044fc07645999f1cade84efe449f3bf81d",
     "Go, 106 files added, binary"),
    ("multi-language import", "scoutbin/digest", "55057e53a893b37e437673d973ea7120fd0cae22", "a8d6b10a48272a24cf08d10abe7727130a79aabf",
     "Go, Java, C#, Python, Node, lockfiles"),
    ("dependency upgrade", "i4n", "b408f702a9ab9f1df272dff91df10b2197259c28", "f91f7876cfd269d29c3b44234174a82411fcfa70",
     "TypeScript, lockfile"),
    ("feature", "i4n", "f91f7876cfd269d29c3b44234174a82411fcfa70", "0d6c7a5c57e11f669a1c2ec3f21f4e1411dd9c01",
     "TypeScript"),
    ("workflows and lockfile", "scoutbin/spine", "601985abdfa2adb1093cc8ca69918dc06019ecbe", "80e5dac2de13d0956f68392ee88559e355cf308c",
     "YAML, JSON, Go, pnpm lockfile"),
]

LOCKFILES = {"go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "Cargo.lock", "poetry.lock",
             "packages.lock.json"}
HUNK = re.compile(rb"^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@")
FILE_HEAD = re.compile(r"^(?P<path>\S.*) \((?P<status>added|modified|deleted|renamed|mode)(?:[ ,][^)]*)?\)$")
RUN = re.compile(r"^@@ (?:-(\d+)(?:,\d+)? ?)?(?:\+(\d+)(?:,\d+)? ?)?@@")
REMOVED_SYM = re.compile(r"^removed .*  lines (\d+)(?:-(\d+))?$")
FORMATTING = re.compile(r"^formatting only, \d+ lines? \((?:old (\d+)-(\d+))?(?:, )?(?:new (\d+)-(\d+))?\)$")


def run(cmd, cwd, stdin=None):
    start = time.perf_counter()
    p = subprocess.run(cmd, cwd=cwd, env=ENV, input=stdin, capture_output=True)
    return (time.perf_counter() - start) * 1000, p


def measure(cmd, cwd, stdin=None):
    times, p = [], None
    for _ in range(RUNS):
        ms, p = run(cmd, cwd, stdin)
        if p.returncode != 0:
            sys.exit(f"{cmd} exited {p.returncode}: {p.stderr.decode(errors='replace')}")
        times.append(ms)
    out = p.stdout
    return {"ms": statistics.median(times), "bytes": len(out), "lines": out.count(10),
            "tokens": (len(out) + 3) // 4, "out": out}


def tokens(n):
    return (n + 3) // 4


def pct(value, base):
    return f"{(value - base) / base * 100:+.1f}%" if base else "n/a"


class Block:
    def __init__(self):
        self.header = self.hunkhead = self.context = self.other = self.total = 0
        self.path = self.old = None
        self.deleted = self.binary = False
        self.added, self.removed = [], []  # (line, text, bytes)


def parse_patch(raw):
    blocks, cur, in_hunk, old, new = [], None, False, 0, 0
    for line in io.BytesIO(raw):
        if line.startswith(b"diff --git "):
            cur, in_hunk = Block(), False
            blocks.append(cur)
            names = line[len(b"diff --git "):].rstrip(b"\n").split(b" b/")
            cur.path = names[-1].decode("utf-8", "surrogateescape")
        cur.total += len(line)
        if in_hunk and line[:1] in (b" ", b"+", b"-", b"\\"):
            kind = line[:1]
            text = line[1:].rstrip(b"\n").decode("utf-8", "surrogateescape")
            if kind == b"+":
                cur.added.append((new, text, len(line)))
                new += 1
            elif kind == b"-":
                cur.removed.append((old, text, len(line)))
                old += 1
            elif kind == b" ":
                cur.context += len(line)
                old, new = old + 1, new + 1
            else:
                cur.other += len(line)
            continue
        m = HUNK.match(line)
        if m:
            in_hunk, old, new = True, int(m[1]), int(m[2])
            cur.hunkhead += len(line)
            continue
        if line.startswith(b"diff --git "):
            cur.header += len(line)
            continue
        cur.header += len(line)
        if line.startswith(b"+++ b/"):
            cur.path = line[6:].rstrip(b"\n").split(b"\t")[0].decode("utf-8", "surrogateescape")
        elif line.startswith(b"+++ /dev/null"):
            cur.deleted = True
        elif line.startswith(b"--- a/") and cur.deleted:
            cur.path = line[6:].rstrip(b"\n").split(b"\t")[0].decode("utf-8", "surrogateescape")
        elif line.startswith(b"deleted file mode"):
            cur.deleted = True
        elif line.startswith(b"rename to "):
            cur.path = line[10:].rstrip(b"\n").decode("utf-8", "surrogateescape")
        elif line.startswith((b"Binary files ", b"GIT binary patch")):
            cur.binary = True
    return blocks


def reason(b):
    name = os.path.basename(b.path)
    if b.binary:
        return "binary"
    if name in LOCKFILES:
        return "lockfile"
    if b.path.startswith(("vendor/", "node_modules/")):
        return "vendored"
    return "generated"


def parse_review(text):
    """Return (files, shown, deleted, removed_symbols, formatting) from review's text output.

    formatting maps a path to the (side, start, end) ranges of its formatting only runs."""
    files, shown, deleted, removed, formatting, cur = [], Counter(), {}, {}, {}, None
    old = new = 0
    in_skipped = False
    for line in text.split("\n"):
        if in_skipped and line.startswith(" "):
            continue
        in_skipped = line.startswith("skipped:")
        if line.startswith("@@ "):
            m = RUN.match(line)
            old, new = int(m[1] or 0), int(m[2] or 0)
            continue
        if line[:1] in ("+", "-") and cur:
            if line[0] == "-":
                shown[(cur, "-", old, line[1:])] += 1
                old += 1
            else:
                shown[(cur, "+", new, line[1:])] += 1
                new += 1
            continue
        if line.startswith(" ") and cur:
            old, new = old + 1, new + 1
            continue
        if line.startswith(("review ", "skipped:", "no changes")) or not line:
            continue
        m = FORMATTING.match(line)
        if m and cur:
            for side, a, b in (("old", m[1], m[2]), ("new", m[3], m[4])):
                if a:
                    formatting.setdefault(cur, []).append((side, int(a), int(b)))
            continue
        m = REMOVED_SYM.match(line)
        if m and cur:
            removed.setdefault(cur, []).append((int(m[1]), int(m[2] or m[1])))
            continue
        m = FILE_HEAD.match(line)
        if m:
            cur = m["path"]
            files.append(cur)
            if m["status"] == "deleted":
                n = re.search(r", (\d+) lines?\)$", line)
                deleted[cur] = int(n[1]) if n else None
    return files, shown, deleted, removed, formatting


def collapsed_kind(path, line, deleted, removed, formatting, side="old"):
    if path in deleted:
        return "file"
    if any(s <= line <= e for s, e in removed.get(path, [])):
        return "symbol"
    if any(d == side and s <= line <= e for d, s, e in formatting.get(path, [])):
        return "formatting"
    return None


def quality(raw, review_text):
    """Compare the changed lines of a raw patch with those review prints."""
    blocks = parse_patch(raw)
    files, shown, deleted, removed, formatting = parse_review(review_text)
    listed = set(files)
    kept = [b for b in blocks if b.path in listed]
    added = [(b.path, "+", n, t) for b in kept for n, t, _ in b.added]
    rem = [(b.path, "-", n, t) for b in kept for n, t, _ in b.removed]
    pool = Counter(shown)
    lost_added = []
    counts = Counter()
    for k in added:
        if pool[k] > 0:
            pool[k] -= 1
        elif collapsed_kind(k[0], k[2], deleted, removed, formatting, "new") == "formatting":
            counts["formatting_added"] += 1
        else:
            lost_added.append(k)
    lost_removed, named_files, named_syms = [], set(), set()
    for k in rem:
        if pool[k] > 0:
            pool[k] -= 1
            counts["shown"] += 1
            continue
        c = collapsed_kind(k[0], k[2], deleted, removed, formatting)
        if c is None:
            lost_removed.append(k)
            continue
        counts[c] += 1
        if c == "file":
            named_files.add(k[0])
        elif c == "symbol":
            named_syms.add((k[0], next(r for r in removed[k[0]] if r[0] <= k[2] <= r[1])))
    counts_ok = all(deleted[p] is None or deleted[p] == sum(1 for k in rem if k[0] == p) for p in named_files)
    return {"blocks": blocks, "kept": kept, "added": len(added), "added_found": len(added) - len(lost_added),
            "lost_added": lost_added, "removed": len(rem), "counts": counts, "lost_removed": lost_removed,
            "files": named_files, "symbols": named_syms, "deleted_counts_ok": counts_ok,
            "deleted": deleted, "removed_symbols": removed, "formatting": formatting}


def attribution(doc):
    sym = hunk_parsed = hunk_plain = double = 0
    for f in doc["results"]["files"]:
        in_sym = set()
        for s in f["symbols"]:
            for c in s.get("changes") or []:
                if c["kind"] not in ("context", "formatting"):
                    in_sym.add((c["kind"], c["line"], c["text"]))
        sym += len(in_sym)
        for h in f["hunks"]:
            for c in h["lines"]:
                if c["kind"] in ("context", "formatting"):
                    continue
                if (c["kind"], c["line"], c["text"]) in in_sym:
                    double += 1
                elif f["parsed"]:
                    hunk_parsed += 1
                else:
                    hunk_plain += 1
    return sym, hunk_parsed, hunk_plain, double


def noise(blocks, listed, deleted, removed, formatting):
    cat = Counter()
    skipped = Counter()
    for b in blocks:
        if b.path not in listed:
            r = reason(b)
            cat[r] += b.total
            skipped[r] += 1
            continue
        cat["headers"] += b.header
        cat["context"] += b.context
        cat["kept"] += b.hunkhead + b.other
        for n, _, size in b.removed:
            cat["collapsed" if collapsed_kind(b.path, n, deleted, removed, formatting) else "kept"] += size
        cat["kept"] += sum(size for _, _, size in b.added)
    return cat, skipped


def review(*args, repo=None, stdin=None):
    cmd = [RV, *args]
    if repo:
        cmd += ["--root", repo]
    cwd = repo or HOME
    return measure(cmd, cwd, stdin)


def analyse(name, repo, a, b, shape):
    path = os.path.join(CODE, repo)
    rng = f"{a}...{b}"
    for sha in (a, b):
        if subprocess.run(["git", "-C", path, "cat-file", "-e", sha + "^{commit}"], env=ENV).returncode:
            sys.exit(f"{path} has no commit {sha}")
    git = lambda *args: measure(["git", *args, rng], path)
    base3, base1, base0 = git("diff"), git("diff", "-U1"), git("diff", "-U0")
    histogram = run(["git", "diff", "--no-ext-diff", "--no-textconv", "--histogram", "-U0", "--find-renames", rng], path)[1].stdout
    rd = review("diff", rng, repo=path)
    rs = review("summary", rng, repo=path)
    pd = review("diff", stdin=base3["out"])
    ps = review("summary", stdin=base3["out"])
    doc = json.loads(review("diff", "--json", rng, repo=path)["out"])
    q = quality(histogram, rd["out"].decode("utf-8", "surrogateescape"))
    qp = quality(base3["out"], pd["out"].decode("utf-8", "surrogateescape"))
    sym, hunk_parsed, hunk_plain, double = attribution(doc)
    blocks = parse_patch(base3["out"])
    listed = {f["path"] for f in doc["results"]["files"]}
    cat, skipped = noise(blocks, listed, q["deleted"], q["removed_symbols"], q["formatting"])
    expected = Counter()
    for k, v in doc["skipped"].items():
        expected["generated" if k in ("generated", "minified", "large") else k] += v
    expected = {k: v for k, v in expected.items() if v}
    got = dict(skipped)
    check = expected == got
    flat = parse_patch(histogram)
    return {"name": name, "repo": repo, "shape": shape, "range": rng, "files": len(blocks),
            "skipped": sum(skipped.values()), "plus": sum(len(x.added) for x in flat),
            "minus": sum(len(x.removed) for x in flat),
            "cmds": [("`git diff`", base3), ("`git diff -U1`", base1), ("`git diff -U0`", base0), ("`review diff`", rd),
                     ("`review summary`", rs), ("`git diff \\| review diff`", pd), ("`git diff \\| review summary`", ps)],
            "q": q, "qp": qp, "attr": (sym, hunk_parsed, hunk_plain, double), "noise": cat, "skip_check": check,
            "skip_expected": expected, "skip_got": got}


def table(header, rows, right_from=1):
    print("| " + " | ".join(header) + " |")
    print("| " + " | ".join("---" if i < right_from else "--:" for i in range(len(header))) + " |")
    for r in rows:
        print("| " + " | ".join(str(c) for c in r) + " |")
    print()


def total_row(label, rows):
    return [label, *rows]


def main():
    results = [analyse(*c) for c in CORPUS]
    sha = subprocess.run([RV, "--version"], capture_output=True, env=ENV).stdout.decode().strip()
    print(f"review binary: {sha}\n")

    print("## Corpus\n")
    table(["Range", "Repository", "Shape", "Commits", "Files", "Skipped", "Added", "Removed"],
          [[r["name"], r["repo"], r["shape"], f"`{r['range'][:7]}...{r['range'][-40:][:7]}`", r["files"], r["skipped"],
            f"{r['plus']:,}", f"{r['minus']:,}"] for r in results], right_from=4)

    print("## Output size and time\n")
    rows = []
    for r in results:
        rows.append([f"**{r['name']}**", "", "", "", ""])
        for label, c in r["cmds"]:
            rows.append([label, f"{c['bytes']:,}", f"{c['lines']:,}", f"{c['tokens']:,}", f"{c['ms']:,.0f}"])
    table(["Command", "Bytes", "Lines", "Tokens", "Median ms"], rows)

    tot = [{"bytes": 0, "lines": 0, "tokens": 0, "ms": 0.0} for _ in range(7)]
    for r in results:
        for i, (_, c) in enumerate(r["cmds"]):
            for k in tot[i]:
                tot[i][k] += c[k]
    print("## Tokens and reduction\n")
    rows = [[r["name"], *[f"{c['tokens']:,}" for _, c in r["cmds"]]] for r in results]
    rows.append(["**Total**", *[f"**{t['tokens']:,}**" for t in tot]])
    table(["Range", "git diff", "git diff -U1", "git diff -U0", "review diff", "review summary", "pipe diff", "pipe summary"], rows)
    for idx, title in ((0, "git diff"), (1, "git diff -U1"), (2, "git diff -U0")):
        print(f"Change in tokens against `{title}`; negative is smaller.\n")
        rows = [[r["name"], *[pct(r["cmds"][i][1]["tokens"], r["cmds"][idx][1]["tokens"]) for i in range(3, 7)]] for r in results]
        rows.append(["**Total**", *[f"**{pct(tot[i]['tokens'], tot[idx]['tokens'])}**" for i in range(3, 7)]])
        table(["Range", "review diff", "review summary", "pipe diff", "pipe summary"], rows)
    print(f"Total median ms: " + ", ".join(f"{label.strip('`')} {t['ms']:,.0f}" for (label, _), t in zip(results[0]["cmds"], tot)) + "\n")

    print("## Retention and collapsed lines\n")
    rows, A, AF, AP, APF, R, S, F, SY, FM, L = [], 0, 0, 0, 0, 0, 0, 0, 0, 0, 0
    for r in results:
        q, qp = r["q"], r["qp"]
        c = q["counts"]
        coll = c["file"] + c["symbol"] + c["formatting"]
        rows.append([r["name"], q["added"], f"{q['added_found'] / q['added'] * 100:.1f}%" if q["added"] else "n/a",
                     f"{qp['added_found'] / qp['added'] * 100:.1f}%" if qp["added"] else "n/a",
                     q["removed"], c["shown"], c["file"], c["symbol"], c["formatting"],
                     f"{coll / q['removed'] * 100:.0f}%" if q["removed"] else "n/a",
                     len(q["lost_removed"])])
        A += q["added"]; AF += q["added_found"]; AP += qp["added"]; APF += qp["added_found"]
        R += q["removed"]; S += c["shown"]; F += c["file"]; SY += c["symbol"]; FM += c["formatting"]; L += len(q["lost_removed"])
    rows.append(["**Total**", A, f"**{AF / A * 100:.1f}%**", f"**{APF / AP * 100:.1f}%**", R, S, F, SY, FM,
                 f"**{(F + SY + FM) / R * 100:.0f}%**", L])
    table(["Range", "Added lines", "Retained (diff)", "Retained (pipe)", "Removed lines", "Shown", "Collapsed, file deleted",
           "Collapsed, symbol removed", "Collapsed, formatting only", "Collapsed share", "Lost"], rows)
    print("Collapsed removed lines are named by their file (`deleted, N lines`) their symbol (`removed ... lines S-E`) or a `formatting only` marker (added lines in such a run count as retained):")
    for r in results:
        q = r["q"]
        print(f"- {r['name']}: {len(q['files'])} deleted files, {len(q['symbols'])} removed symbols, "
              f"line counts of deleted files match: {'yes' if q['deleted_counts_ok'] else 'NO'}")
    print()
    for r in results:
        for label, key in (("range", "q"), ("pipe", "qp")):
            for k in r[key]["lost_added"][:5]:
                print(f"LOSS ({label}, {r['name']}): added line {k[0]}:{k[2]} {k[3]!r}")
            if key == "q":
                for k in r[key]["lost_removed"][:5]:
                    print(f"LOSS ({label}, {r['name']}): removed line {k[0]}:{k[2]} {k[3]!r}")
    print()

    print("## Attribution\n")
    rows, ts, tp, tn, td = [], 0, 0, 0, 0
    for r in results:
        s, hp, hn, d = r["attr"]
        total = s + hp + hn
        parsed = s + hp
        rows.append([r["name"], total, s, hp, hn, f"{s / total * 100:.0f}%" if total else "n/a",
                     f"{s / parsed * 100:.0f}%" if parsed else "n/a", d])
        ts += s; tp += hp; tn += hn; td += d
    rows.append(["**Total**", ts + tp + tn, ts, tp, tn, f"**{ts / (ts + tp + tn) * 100:.0f}%**",
                 f"**{ts / (ts + tp) * 100:.0f}%**", td])
    table(["Range", "Changed lines shown", "In a named symbol", "Outside a symbol, parsed file", "File without symbols",
           "Attributed, all", "Attributed, parsed files", "Listed twice"], rows)

    print("## Where the tokens of `git diff` go\n")
    cols = ["context", "headers", "lockfile", "generated", "vendored", "binary", "collapsed", "kept"]
    sums = Counter()
    rows = []
    for r in results:
        n = r["noise"]
        sums.update(n)
        rows.append([r["name"], f"{r['cmds'][0][1]['tokens']:,}", *[f"{tokens(n[c]):,}" for c in cols],
                     f"{r['cmds'][3][1]['tokens']:,}"])
    rows.append(["**Total**", f"**{tot[0]['tokens']:,}**", *[f"**{tokens(sums[c]):,}**" for c in cols], f"**{tot[3]['tokens']:,}**"])
    table(["Range", "git diff", "Context", "Headers", "Lockfile", "Generated or minified", "Vendored", "Binary",
           "Collapsed deletions", "Kept", "review diff"], rows)
    print("Skipped-file reasons are classified here from the patch (binary marker, lockfile name, vendor path, otherwise "
          "generated or minified) and checked against the counts in review's JSON:")
    for r in results:
        print(f"- {r['name']}: {'matches' if r['skip_check'] else 'DIFFERS'} (review {r['skip_expected'] or 'none'}, "
              f"patch {r['skip_got'] or 'none'})")


try:
    main()
finally:
    shutil.rmtree(HOME, ignore_errors=True)
