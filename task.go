package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	statuses   = []string{"inbox", "todo", "in-progress", "done", "rejected"}
	priorities = []string{"high", "medium", "low"}
)

func inList(x string, list []string) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

func closed(status string) bool { return status == "done" || status == "rejected" }

// splitCSV splits a comma list, dropping empty items.
func splitCSV(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// normID turns "3", "qw-3" or "QW-0003" into "QW-0003".
func normID(s string) (string, bool) {
	n := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "QW-")
	if n == "" {
		return "", false
	}
	for _, c := range n {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	v, err := strconv.Atoi(n)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("QW-%04d", v), true
}

func idNum(id string) int {
	v, _ := strconv.Atoi(strings.TrimPrefix(id, "QW-"))
	return v
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		s = s[:40]
	}
	s = strings.TrimRight(s, "-")
	if s == "" {
		return "task"
	}
	return s
}

// entry is one frontmatter line: either "key: value" or an unrecognised raw
// line, which is preserved untouched so hand edits are never lost.
type entry struct {
	key, val, raw string
	kv            bool
}

// Task is one markdown file: frontmatter, then a free-form body.
type Task struct {
	Path    string
	entries []entry
	Body    string // everything after the closing "---" line
}

func parseTask(path string) (*Task, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := string(data)
	if !strings.HasPrefix(s, "---\n") {
		return nil, fmt.Errorf("%s: missing frontmatter", filepath.Base(path))
	}
	rest := s[4:]
	t := &Task{Path: path}
	for {
		i := strings.IndexByte(rest, '\n')
		line := rest
		if i >= 0 {
			line, rest = rest[:i], rest[i+1:]
		} else {
			rest = ""
		}
		if line == "---" {
			t.Body = rest
			return t, nil
		}
		if i < 0 {
			return nil, fmt.Errorf("%s: unterminated frontmatter", filepath.Base(path))
		}
		if c := strings.Index(line, ":"); c > 0 {
			t.entries = append(t.entries, entry{key: line[:c], val: strings.TrimPrefix(line[c+1:], " "), kv: true})
		} else {
			t.entries = append(t.entries, entry{raw: line})
		}
	}
}

func (t *Task) Get(k string) string {
	for _, e := range t.entries {
		if e.kv && e.key == k {
			return e.val
		}
	}
	return ""
}

func (t *Task) Set(k, v string) {
	for i, e := range t.entries {
		if e.kv && e.key == k {
			t.entries[i].val = v
			return
		}
	}
	t.entries = append(t.entries, entry{key: k, val: v, kv: true})
}

func (t *Task) Bytes() []byte {
	var b strings.Builder
	b.WriteString("---\n")
	for _, e := range t.entries {
		if e.kv {
			b.WriteString(e.key + ": " + e.val + "\n")
		} else {
			b.WriteString(e.raw + "\n")
		}
	}
	b.WriteString("---\n")
	b.WriteString(t.Body)
	return []byte(b.String())
}

func (t *Task) ID() string       { return t.Get("id") }
func (t *Task) Title() string    { return t.Get("title") }
func (t *Task) Status() string   { return t.Get("status") }
func (t *Task) Priority() string { return t.Get("priority") }
func (t *Task) Assignee() string { return t.Get("assignee") }
func (t *Task) Parent() string   { return t.Get("parent") }
func (t *Task) Labels() []string { return splitCSV(t.Get("labels")) }
func (t *Task) Deps() []string   { return splitCSV(t.Get("depends_on")) }
func (t *Task) rank() int {
	switch t.Priority() {
	case "high":
		return 1
	case "low":
		return 3
	}
	return 2
}

// Snap is a consistent in-memory view of every task, built once per command.
type Snap struct {
	Tasks []*Task // ordered by numeric id
	byID  map[string]*Task
	kids  map[string][]*Task
}

func newSnap(tasks []*Task) *Snap {
	sort.SliceStable(tasks, func(i, j int) bool { return idNum(tasks[i].ID()) < idNum(tasks[j].ID()) })
	sn := &Snap{Tasks: tasks, byID: map[string]*Task{}, kids: map[string][]*Task{}}
	for _, t := range tasks {
		sn.byID[t.ID()] = t
		if p := t.Parent(); p != "" {
			sn.kids[p] = append(sn.kids[p], t)
		}
	}
	return sn
}

func (sn *Snap) add(t *Task) {
	sn.Tasks = append(sn.Tasks, t)
	sn.byID[t.ID()] = t
	if p := t.Parent(); p != "" {
		sn.kids[p] = append(sn.kids[p], t)
	}
}

// Lookup finds a task by user-supplied id; it dies with exit 2 (bad id) or 4 (unknown).
func (sn *Snap) Lookup(raw string) *Task {
	id, ok := normID(raw)
	if !ok {
		die(2, "bad task id: %s", raw)
	}
	t := sn.byID[id]
	if t == nil {
		die(4, "no such task: %s", id)
	}
	return t
}

func (sn *Snap) openChildren(id string) []*Task {
	var out []*Task
	for _, c := range sn.kids[id] {
		if !closed(c.Status()) {
			out = append(out, c)
		}
	}
	return out
}

// A missing dependency blocks rather than passes, so a typo shows up as blocked work.
func (sn *Snap) depsDone(t *Task) bool {
	for _, d := range t.Deps() {
		dt := sn.byID[d]
		if dt == nil || dt.Status() != "done" {
			return false
		}
	}
	return true
}

// A task is ready when it is todo, its dependencies are done, and it has no open
// subtasks (work that was split is done through its children).
func (sn *Snap) isReady(t *Task) bool {
	return t.Status() == "todo" && sn.depsDone(t) && len(sn.openChildren(t.ID())) == 0
}

// ready returns ready tasks, highest priority first, then lowest id.
func (sn *Snap) ready() []*Task {
	var out []*Task
	for _, t := range sn.Tasks {
		if sn.isReady(t) {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank() < out[j].rank() })
	return out
}

// path is the ancestor chain of numeric ids, root first.
func (sn *Snap) path(t *Task) []int {
	p := []int{idNum(t.ID())}
	for cur, n := t, 0; cur.Parent() != "" && n < 20; n++ {
		par := sn.byID[cur.Parent()]
		if par == nil {
			break
		}
		p = append([]int{idNum(par.ID())}, p...)
		cur = par
	}
	return p
}

// treeOrder sorts tasks so each parent is followed by its children.
func (sn *Snap) treeOrder(in []*Task) []*Task {
	out := append([]*Task(nil), in...)
	paths := map[*Task][]int{}
	for _, t := range out {
		paths[t] = sn.path(t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := paths[out[i]], paths[out[j]]
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
	return out
}

func (sn *Snap) wouldCycle(me, parent string) bool {
	for x, i := parent, 0; x != "" && i < 50; i++ {
		if x == me {
			return true
		}
		t := sn.byID[x]
		if t == nil {
			break
		}
		x = t.Parent()
	}
	return false
}
