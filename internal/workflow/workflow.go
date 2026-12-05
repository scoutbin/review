// Package workflow reads GitHub Actions workflows and composite action files
// and reports what a change introduced or altered in them, from the text of
// both sides. Nothing is run and no network is used.
package workflow

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/text"
)

// Rules of a finding.
const (
	RuleTrigger     = "trigger"
	RulePermissions = "permissions"
	RuleUses        = "uses"
	RuleInjection   = "injection"
	RuleSecrets     = "secrets"
)

const (
	workflowDir = ".github/workflows/"
	maxName     = 64
	maxRef      = 80
	maxScopes   = 5
)

// IsAction is whether p is an action metadata file, whose steps are read.
func IsAction(p string) bool {
	lower := strings.ToLower(p)
	base := path.Base(lower)
	return !strings.HasPrefix(lower, workflowDir) && (base == "action.yml" || base == "action.yaml")
}

// Supported is whether the workflow findings of the file at p are read: a
// workflow directly under .github/workflows or an action file at any depth.
func Supported(p string) bool {
	lower := strings.ToLower(p)
	if rest, ok := strings.CutPrefix(lower, workflowDir); ok {
		ext := path.Ext(rest)
		return !strings.Contains(rest, "/") && (ext == ".yml" || ext == ".yaml")
	}
	return IsAction(p)
}

type trigger struct {
	name string
	line int
}

type perms struct {
	line   int
	all    string
	scopes map[string]string
}

func (p *perms) writes(scope string) bool {
	return p != nil && (p.all == "write-all" || p.scopes[scope] == "write")
}

type use struct {
	ref  string
	line int
	step string
}

type script struct {
	where string
	text  string
	line  int
	step  string
}

type job struct {
	id          string
	line        int
	perms       *perms
	secretsLine int
	uses        []use
	scripts     []script
}

type doc struct {
	triggers []trigger
	perms    *perms
	jobs     []job
}

// Diff returns what the head of a workflow or action file introduced or
// altered against the base, in the order of their lines. A nil side is a file
// that does not exist: everything in an added file is new, and a deleted one
// introduces nothing. The error says why a side is not read.
func Diff(p string, base, head []byte) ([]change.WorkflowFinding, error) {
	if head == nil {
		return nil, nil
	}
	composite := IsAction(p)
	b := &doc{}
	if base != nil {
		var err error
		if b, err = read(string(base), composite); err != nil {
			return nil, fmt.Errorf("base %w", err)
		}
	}
	h, err := read(string(head), composite)
	if err != nil {
		return nil, fmt.Errorf("head %w", err)
	}
	out := compare(b, h)
	if len(out) > change.MaxEntries {
		return nil, errors.New("over " + strconv.Itoa(change.MaxEntries) + " findings")
	}
	return out, nil
}

func read(data string, composite bool) (d *doc, err error) {
	defer func() {
		if r := recover(); r != nil {
			pe, ok := r.(*parseError)
			if !ok {
				panic(r)
			}
			d, err = nil, pe
		}
	}()
	return build(parse(data), composite), nil
}

func build(root *node, composite bool) *doc {
	d := &doc{}
	switch root.kind {
	case null:
		return d
	case mapping:
	default:
		fail(root.line, "not a mapping")
	}
	if composite {
		if steps := root.get("runs").get("steps"); steps != nil {
			d.jobs = []job{readSteps(job{}, steps)}
		}
		return d
	}
	d.triggers = readTriggers(root.get("on"))
	d.perms = readPerms(root.get("permissions"))
	jobs := root.get("jobs")
	switch {
	case jobs == nil || jobs.kind == null:
	case jobs.kind != mapping:
		fail(jobs.line, "jobs is not a mapping")
	default:
		for i, id := range jobs.keys {
			v := jobs.vals[i]
			if v.kind != mapping {
				fail(v.line, "job is not a mapping")
			}
			j := job{id: id, line: jobs.klns[i], perms: readPerms(v.get("permissions"))}
			if u := v.get("uses"); u != nil && u.kind != null {
				j.uses = append(j.uses, use{ref: scalarText(u), line: u.line})
			}
			if s := v.get("secrets"); s != nil && s.kind == scalar && strings.EqualFold(strings.TrimSpace(s.text), "inherit") {
				j.secretsLine = s.line
			}
			d.jobs = append(d.jobs, readSteps(j, v.get("steps")))
		}
	}
	return d
}

func scalarText(n *node) string {
	if n.kind != scalar {
		fail(n.line, "expected a scalar")
	}
	return strings.TrimSpace(n.text)
}

func readTriggers(n *node) []trigger {
	switch {
	case n == nil || n.kind == null:
		return nil
	case n.kind == scalar:
		return []trigger{{strings.ToLower(strings.TrimSpace(n.text)), n.line}}
	case n.kind == sequence:
		var out []trigger
		for _, it := range n.items {
			out = append(out, trigger{strings.ToLower(scalarText(it)), it.line})
		}
		return out
	}
	var out []trigger
	for i, k := range n.keys {
		out = append(out, trigger{strings.ToLower(k), n.klns[i]})
	}
	return out
}

func readPerms(n *node) *perms {
	switch {
	case n == nil:
		return nil
	case n.kind == null:
		return &perms{line: n.line}
	case n.kind == scalar:
		all := strings.ToLower(strings.TrimSpace(n.text))
		if all != "write-all" && all != "read-all" {
			fail(n.line, "unsupported permissions")
		}
		return &perms{line: n.line, all: all}
	case n.kind != mapping:
		fail(n.line, "unsupported permissions")
	}
	p := &perms{line: n.line, scopes: map[string]string{}}
	for i, k := range n.keys {
		v := n.vals[i]
		if v.kind == null {
			continue
		}
		p.scopes[strings.ToLower(k)] = strings.ToLower(scalarText(v))
	}
	return p
}

// readSteps adds the run scripts, github-script scripts and uses references of
// the steps to j.
func readSteps(j job, steps *node) job {
	switch {
	case steps == nil || steps.kind == null:
		return j
	case steps.kind != sequence:
		fail(steps.line, "steps is not a sequence")
	}
	for i, s := range steps.items {
		if s.kind != mapping {
			fail(s.line, "step is not a mapping")
		}
		label := "#" + strconv.Itoa(i+1)
		for _, key := range []string{"id", "name"} {
			if v := s.get(key); v != nil && v.kind == scalar && strings.TrimSpace(v.text) != "" {
				label = strings.TrimSpace(v.text)
			}
		}
		label = text.Clip(label, maxName)
		var action string
		if u := s.get("uses"); u != nil && u.kind != null {
			action = scalarText(u)
			j.uses = append(j.uses, use{ref: action, line: u.line, step: label})
		}
		if r := s.get("run"); r != nil && r.kind != null {
			j.scripts = append(j.scripts, script{"run", scalarText(r), r.line, label})
		}
		if strings.EqualFold(refName(action), "actions/github-script") {
			if sc := s.get("with").get("script"); sc != nil && sc.kind != null {
				j.scripts = append(j.scripts, script{"github-script", scalarText(sc), sc.line, label})
			}
		}
	}
	return j
}

// compare lists the findings of the head that the base does not have.
func compare(base, head *doc) []change.WorkflowFinding {
	var out []change.WorkflowFinding
	add := func(rule, job, step string, detail change.Parts, line int, notable bool) {
		out = append(out, change.WorkflowFinding{Rule: rule, Job: text.Clip(job, maxName), Step: step, Detail: detail.String(), Parts: detail, Line: line, Notable: notable})
	}
	for _, t := range head.triggers {
		if (t.name == "pull_request_target" || t.name == "workflow_run") && !slices.ContainsFunc(base.triggers, func(b trigger) bool { return b.name == t.name }) {
			add(RuleTrigger, "", "", change.Parts{}.Plain("trigger added: ").Value(t.name), t.line, true)
		}
	}
	if d := widened(base.perms, head.perms); d != nil {
		add(RulePermissions, "", "", d, lineOf(head.perms, 0), true)
	}
	baseJobs := map[string]*job{}
	for i := range base.jobs {
		baseJobs[base.jobs[i].id] = &base.jobs[i]
	}
	for i := range head.jobs {
		j := &head.jobs[i]
		bj := baseJobs[j.id]
		var bp *perms
		if bj != nil {
			if bp = bj.perms; bp == nil {
				bp = base.perms
			}
		}
		if j.perms != nil || bj != nil && bj.perms != nil {
			hp := j.perms
			if hp == nil {
				hp = head.perms
			}
			if d := widened(bp, hp); d != nil {
				add(RulePermissions, j.id, "", d, lineOf(j.perms, j.line), true)
			}
		}
		if j.secretsLine > 0 && (bj == nil || bj.secretsLine == 0) {
			add(RuleSecrets, j.id, "", change.Parts{}.Plain("secrets: inherit added"), j.secretsLine, true)
		}
		for _, u := range usesFindings(bj, j) {
			add(RuleUses, j.id, u.step, u.detail, u.line, u.notable)
		}
		for _, f := range injections(bj, j) {
			add(RuleInjection, j.id, f.step, f.detail, f.line, true)
		}
	}
	slices.SortStableFunc(out, func(a, b change.WorkflowFinding) int { return a.Line - b.Line })
	return out
}

func lineOf(p *perms, fallback int) int {
	if p == nil {
		return fallback
	}
	return p.line
}

// widened says what a change of permissions grants. A scope is widened when it
// is write after the change and was not write before at the same place, where
// write-all is write for every scope and an absent key before is not write.
// Removing the key where it restricted is reported too, as the repository
// default then applies. Narrowing is not.
func widened(base, head *perms) change.Parts {
	if head == nil {
		if base != nil && base.all != "write-all" {
			return change.Parts{}.Plain("permissions removed")
		}
		return nil
	}
	if head.all == "write-all" {
		if base != nil && base.all == "write-all" {
			return nil
		}
		return change.Parts{}.Plain("permissions widened: write-all")
	}
	var scopes []string
	for s, level := range head.scopes {
		if level == "write" && !base.writes(s) {
			scopes = append(scopes, s)
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	slices.Sort(scopes)
	more := len(scopes) - min(len(scopes), maxScopes)
	out := change.Parts{}.Plain("permissions widened: ")
	for i, scope := range scopes[:len(scopes)-more] {
		if i > 0 {
			out = out.Plain(", ")
		}
		out = out.Value(text.Clip(scope, maxName)).Plain(" write")
	}
	if more > 0 {
		out = out.Plain(", +" + strconv.Itoa(more) + " more")
	}
	return out
}

type finding struct {
	step    string
	detail  change.Parts
	line    int
	notable bool
}

var hex40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// refName is the action or image a uses reference names, without its version.
func refName(ref string) string {
	if image, ok := strings.CutPrefix(ref, "docker://"); ok {
		image, _, _ = strings.Cut(image, "@")
		if i := strings.LastIndexByte(image, ':'); i > strings.LastIndexByte(image, '/') {
			image = image[:i]
		}
		return image
	}
	if i := strings.LastIndexByte(ref, '@'); i >= 0 {
		return ref[:i]
	}
	return ref
}

// versionOf is what follows the name of a uses reference.
func versionOf(ref string) string {
	if i := strings.LastIndexByte(ref, '@'); i >= 0 {
		return ref[i+1:]
	}
	if strings.HasPrefix(ref, "docker://") {
		if i := strings.LastIndexByte(ref, ':'); i > strings.LastIndexByte(ref, '/') {
			return ref[i+1:]
		}
	}
	return ""
}

// pinned is whether a reference names a full commit, or an image by a sha256
// digest.
func pinned(ref string) bool {
	if image, ok := strings.CutPrefix(ref, "docker://"); ok {
		_, digest, found := strings.Cut(image, "@sha256:")
		return found && len(digest) == 64 && strings.Trim(digest, "0123456789abcdef") == ""
	}
	return hex40.MatchString(versionOf(ref))
}

func shortVersion(v string) string {
	if hex40.MatchString(v) {
		return v[:7]
	}
	return text.Clip(v, 24)
}

// usesFindings lists the uses references of j that the base job does not have.
// A reference that is not pinned is notable. A pinned one that is added or
// changed is listed too, and is not.
func usesFindings(base, head *job) []finding {
	var old []use
	if base != nil {
		old = base.uses
	}
	exact, byName := map[string][]int{}, map[string][]int{}
	for i, u := range old {
		exact[u.ref] = append(exact[u.ref], i)
		byName[refName(u.ref)] = append(byName[refName(u.ref)], i)
	}
	taken := make([]bool, len(old))
	pop := func(m map[string][]int, key string) (int, bool) {
		q := m[key]
		defer func() { m[key] = q }()
		for len(q) > 0 {
			i := q[0]
			q = q[1:]
			if !taken[i] {
				taken[i] = true
				return i, true
			}
		}
		return 0, false
	}
	var fresh []use
	for _, u := range head.uses {
		if _, ok := pop(exact, u.ref); !ok && !strings.HasPrefix(u.ref, "./") {
			fresh = append(fresh, u)
		}
	}
	var out []finding
	for _, u := range fresh {
		name := text.Clip(refName(u.ref), maxRef)
		from, changed := pop(byName, refName(u.ref))
		f := finding{step: u.step, line: u.line, notable: !pinned(u.ref)}
		switch {
		case !f.notable && changed:
			f.detail = change.Parts{}.Plain("uses pinned commit changed: ").Value(name).Plain(", ").
				Value(shortVersion(versionOf(old[from].ref))).Plain(" -> ").Value(shortVersion(versionOf(u.ref)))
		case !f.notable:
			f.detail = change.Parts{}.Plain("uses added, pinned: ").Value(name + "@" + shortVersion(versionOf(u.ref)))
		case changed:
			f.detail = change.Parts{}.Plain("uses not pinned to a commit: ").Value(text.Clip(u.ref, maxRef)).
				Plain(", changed from ").Value(shortVersion(versionOf(old[from].ref)))
		default:
			f.detail = change.Parts{}.Plain("uses not pinned to a commit: ").Value(text.Clip(u.ref, maxRef)).Plain(", added")
		}
		out = append(out, f)
	}
	return out
}

// Contexts that a person outside the repository can write to, as the
// documentation of GitHub lists them. A * stands for any one name or index.
var untrusted = [][]string{
	strings.Split("github.head_ref", "."),
	strings.Split("github.event.issue.title", "."),
	strings.Split("github.event.issue.body", "."),
	strings.Split("github.event.pull_request.title", "."),
	strings.Split("github.event.pull_request.body", "."),
	strings.Split("github.event.pull_request.head.ref", "."),
	strings.Split("github.event.pull_request.head.label", "."),
	strings.Split("github.event.pull_request.head.repo.default_branch", "."),
	strings.Split("github.event.comment.body", "."),
	strings.Split("github.event.review.body", "."),
	strings.Split("github.event.review_comment.body", "."),
	strings.Split("github.event.discussion.title", "."),
	strings.Split("github.event.discussion.body", "."),
	strings.Split("github.event.pages.*.page_name", "."),
	strings.Split("github.event.commits.*.message", "."),
	strings.Split("github.event.commits.*.author.email", "."),
	strings.Split("github.event.commits.*.author.name", "."),
	strings.Split("github.event.head_commit.message", "."),
	strings.Split("github.event.head_commit.author.email", "."),
	strings.Split("github.event.head_commit.author.name", "."),
	strings.Split("github.event.workflow_run.head_branch", "."),
	strings.Split("github.event.workflow_run.head_commit.message", "."),
	strings.Split("github.event.workflow_run.head_commit.author.email", "."),
	strings.Split("github.event.workflow_run.head_commit.author.name", "."),
	strings.Split("github.event.workflow_run.head_repository.description", "."),
	strings.Split("github.event.workflow_run.pull_requests.*.head.ref", "."),
}

var (
	bracketName  = regexp.MustCompile(`\[\s*['"]([^'"\]]*)['"]\s*\]`)
	bracketIndex = regexp.MustCompile(`\[\s*(?:[0-9]+|\*)\s*\]`)
	stringLit    = regexp.MustCompile(`'[^']*'`)
	contextPath  = regexp.MustCompile(`(?:^|[^a-z0-9_.\-])(github(?:\.[a-z0-9_*\-]+)*)`)
)

// untrustedPaths returns the untrusted contexts that the body of an
// expression reads. Contexts are case-insensitive, and github['event'].x and
// github.event.commits[0].message are the same as their dotted forms. A path
// that stops before an untrusted one, such as github.event, reads it too.
func untrustedPaths(body string) []string {
	body = strings.ToLower(body)
	body = bracketName.ReplaceAllString(body, ".$1")
	body = bracketIndex.ReplaceAllString(body, ".*")
	body = stringLit.ReplaceAllString(body, "''")
	var out []string
	for _, m := range contextPath.FindAllStringSubmatch(body, -1) {
		segs := strings.Split(m[1], ".")
		if slices.ContainsFunc(untrusted, func(u []string) bool { return reads(segs, u) }) && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

func reads(path, pattern []string) bool {
	if len(path) > len(pattern) {
		return false
	}
	for i, s := range path {
		if s != pattern[i] && s != "*" && pattern[i] != "*" {
			return false
		}
	}
	return true
}

type reference struct {
	path string
	line int
}

// expressions finds the untrusted contexts that the ${{ }} expressions of a
// script read, with the line of each expression.
func expressions(s string, line int) []reference {
	var out []reference
	last := 0
	for {
		i := strings.Index(s[last:], "${{")
		if i < 0 {
			return out
		}
		start := last + i
		line += strings.Count(s[last:start], "\n")
		last = start
		body := s[start+3:]
		end := strings.Index(body, "}}")
		if end >= 0 {
			body = body[:end]
		}
		for _, p := range untrustedPaths(body) {
			out = append(out, reference{p, line})
		}
		if end < 0 {
			return out
		}
		line += strings.Count(s[start:start+3+end], "\n")
		last = start + 3 + end
	}
}

// injections lists the untrusted contexts that expressions in the scripts of j
// read and that the base job does not read in the same kind of script.
func injections(base, head *job) []finding {
	seen := map[string]int{}
	if base != nil {
		for _, sc := range base.scripts {
			for _, r := range expressions(sc.text, sc.line) {
				seen[sc.where+" "+r.path]++
			}
		}
	}
	var out []finding
	for _, sc := range head.scripts {
		for _, r := range expressions(sc.text, sc.line) {
			key := sc.where + " " + r.path
			if seen[key] > 0 {
				seen[key]--
				continue
			}
			out = append(out, finding{sc.step, change.Parts{}.Plain("untrusted input in " + sc.where + ": ").Value(text.Clip(r.path, maxRef)), r.line, true})
		}
	}
	return out
}
