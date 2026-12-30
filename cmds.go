package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// args is a tiny flag cursor: commands walk their arguments with it.
type args struct {
	a []string
	i int
}

func (p *args) more() bool   { return p.i < len(p.a) }
func (p *args) next() string { v := p.a[p.i]; p.i++; return v }
func (p *args) val(flag string) string {
	if !p.more() {
		die(2, "%s needs a value", flag)
	}
	return p.next()
}

func readStdin() string {
	b, _ := io.ReadAll(os.Stdin)
	return string(b)
}

func oneLine(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) }

// ---------------------------------------------------------------- init

func cmdInit(a []string) {
	mode := ""
	for _, f := range a {
		switch f {
		case "--local":
			mode = "local"
		case "--shared":
			mode = "shared"
		default:
			die(2, "init: unknown option %s", f)
		}
	}
	g := gitCommonDir()
	if mode == "" {
		mode = "local"
		if g != "" {
			mode = "shared"
		}
	}
	var dir string
	if mode == "shared" {
		if g == "" {
			die(2, "--shared needs a git repository (use --local)")
		}
		dir = filepath.Join(g, "qwer")
	} else {
		cwd, _ := os.Getwd()
		dir = filepath.Join(cwd, ".qwer")
	}
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		die(1, "%v", err)
	}
	if mode == "local" {
		gi := filepath.Join(dir, ".gitignore")
		if _, err := os.Stat(gi); err != nil {
			os.WriteFile(gi, []byte(".lock/\n.tmp.*\n.last\n"), 0o644)
		}
	}
	fmt.Printf("queue: %s (%s)\n", dir, mode)
}

// ---------------------------------------------------------------- add / split

type addInput struct {
	Title, Priority, Status, Assignee, Body, Parent string
	StatusSet                                       bool
	Labels, Deps                                    []string
}

// addTask files one task. Call with the lock held; sn must be current.
func addTask(s *Store, sn *Snap, in addInput) string {
	if in.Priority == "" {
		in.Priority = "medium"
	}
	if in.Status == "" {
		in.Status = "inbox"
	}
	if !inList(in.Status, statuses) {
		die(2, "bad status '%s' (one of: %s)", in.Status, strings.Join(statuses, " "))
	}
	if !inList(in.Priority, priorities) {
		die(2, "bad priority '%s' (one of: %s)", in.Priority, strings.Join(priorities, " "))
	}
	if in.Parent != "" {
		p := sn.byID[in.Parent]
		if p == nil {
			die(4, "no such parent task: %s", in.Parent)
		}
		if closed(p.Status()) {
			die(5, "parent %s is %s; reopen it first", in.Parent, p.Status())
		}
		if !in.StatusSet { // subtasks go straight into the queue unless told otherwise
			in.Status = "todo"
		}
	}
	title := oneLine(in.Title)
	id := fmt.Sprintf("QW-%04d", s.nextNum())
	t := &Task{Path: filepath.Join(s.Q, "tasks", id+"-"+slugify(title)+".md")}
	for _, kv := range [][2]string{
		{"id", id}, {"title", title}, {"status", in.Status}, {"priority", in.Priority},
		{"assignee", in.Assignee}, {"labels", strings.Join(in.Labels, ",")},
		{"depends_on", strings.Join(in.Deps, ",")}, {"parent", in.Parent}, {"created", now()},
	} {
		t.Set(kv[0], kv[1])
	}
	if in.Body != "" {
		t.Body = "\n" + in.Body + "\n"
	}
	s.Save(t)
	sn.add(t)
	return id
}

func cmdAdd(argv []string) {
	p := &args{a: argv}
	var in addInput
	title := ""
	for p.more() {
		switch f := p.next(); f {
		case "-p", "--priority":
			in.Priority = p.val(f)
		case "-s", "--status":
			in.Status, in.StatusSet = p.val(f), true
		case "-a", "--assignee":
			in.Assignee = p.val(f)
		case "-l", "--label":
			in.Labels = append(in.Labels, splitCSV(p.val(f))...)
		case "-P", "--parent":
			v := p.val(f)
			id, ok := normID(v)
			if !ok {
				die(2, "bad task id: %s", v)
			}
			in.Parent = id
		case "-d", "--depends-on":
			v := p.val(f)
			id, ok := normID(v)
			if !ok {
				die(2, "bad task id: %s", v)
			}
			in.Deps = append(in.Deps, id)
		case "-b", "--body":
			in.Body = p.val(f)
		default:
			if strings.HasPrefix(f, "-") {
				die(2, "add: unknown option %s", f)
			}
			if title != "" {
				die(2, "add: one title only (quote it)")
			}
			title = f
		}
	}
	if title == "" {
		die(2, "usage: qwer add <title> [-p high|medium|low] [-s status] [-l label] [-d QW-1] [-P parent] [-a who] [-b body|-]")
	}
	in.Title = title
	if in.Body == "-" {
		in.Body = strings.TrimRight(readStdin(), "\n")
	}
	s := openQueue()
	defer s.Lock()()
	fmt.Println(addTask(s, s.Load(), in))
}

// split breaks a task into subtasks under one lock, so the group lands together.
func cmdSplit(a []string) {
	if len(a) < 2 {
		die(2, "usage: qwer split <parent-id> <title> [<title>...]")
	}
	s := openQueue()
	defer s.Lock()()
	sn := s.Load()
	parent := sn.Lookup(a[0]).ID()
	for _, title := range a[1:] {
		fmt.Println(addTask(s, sn, addInput{Title: title, Parent: parent}))
	}
}

// ---------------------------------------------------------------- list / ready / show

type taskJSON struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Status         string   `json:"status"`
	Priority       string   `json:"priority"`
	Assignee       string   `json:"assignee"`
	Labels         []string `json:"labels"`
	DependsOn      []string `json:"depends_on"`
	Parent         string   `json:"parent"`
	Children       []string `json:"children"`
	ChildrenClosed int      `json:"children_closed"`
	Created        string   `json:"created"`
	Ready          bool     `json:"ready"`
	Path           string   `json:"path"`
	Body           string   `json:"body"`
}

func (sn *Snap) toJSON(t *Task) taskJSON {
	j := taskJSON{
		ID: t.ID(), Title: t.Title(), Status: t.Status(), Priority: t.Priority(),
		Assignee: t.Assignee(), Labels: t.Labels(), DependsOn: t.Deps(), Parent: t.Parent(),
		Children: []string{}, Created: t.Get("created"), Ready: sn.isReady(t), Path: t.Path,
		Body: strings.Trim(t.Body, "\n"),
	}
	for _, c := range sn.kids[t.ID()] {
		j.Children = append(j.Children, c.ID())
		if closed(c.Status()) {
			j.ChildrenClosed++
		}
	}
	return j
}

func printJSON(v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	os.Stdout.Write(buf.Bytes())
}

func printTasks(sn *Snap, tasks []*Task, asJSON, tree bool) {
	if asJSON {
		out := make([]taskJSON, 0, len(tasks))
		for _, t := range tasks {
			out = append(out, sn.toJSON(t))
		}
		printJSON(out)
		return
	}
	for _, t := range tasks {
		pad := ""
		if tree {
			pad = strings.Repeat("  ", len(sn.path(t))-1)
		}
		who := t.Assignee()
		if who == "" {
			who = "-"
		}
		fmt.Printf("%-8s %-11s %-6s %-14s %s%s\n", t.ID(), t.Status(), t.Priority(), who, pad, t.Title())
	}
}

func cmdList(argv []string) {
	p := &args{a: argv}
	var st, as, lb string
	asJSON := false
	for p.more() {
		switch f := p.next(); f {
		case "-s", "--status":
			st = p.val(f)
		case "-a", "--assignee":
			as = p.val(f)
		case "-l", "--label":
			lb = p.val(f)
		case "--json":
			asJSON = true
		default:
			die(2, "list: unknown option %s", f)
		}
	}
	sn := openQueue().Load()
	var keep []*Task
	for _, t := range sn.Tasks {
		if (st == "" || t.Status() == st) && (as == "" || t.Assignee() == as) && (lb == "" || inList(lb, t.Labels())) {
			keep = append(keep, t)
		}
	}
	printTasks(sn, sn.treeOrder(keep), asJSON, true)
}

func cmdReady(a []string) {
	sn := openQueue().Load()
	printTasks(sn, sn.ready(), len(a) > 0 && a[0] == "--json", false)
}

func cmdShow(a []string) {
	id, asJSON := "", false
	for _, f := range a {
		if f == "--json" {
			asJSON = true
		} else {
			id = f
		}
	}
	if id == "" {
		die(2, "usage: qwer show <id> [--json]")
	}
	sn := openQueue().Load()
	t := sn.Lookup(id)
	if asJSON {
		printJSON(sn.toJSON(t))
		return
	}
	os.Stdout.Write(t.Bytes())
	if kids := sn.kids[t.ID()]; len(kids) > 0 {
		n := 0
		for _, c := range kids {
			if closed(c.Status()) {
				n++
			}
		}
		fmt.Printf("\n## Subtasks (%d/%d closed)\n\n", n, len(kids))
		for _, c := range kids {
			fmt.Printf("- %s [%s] %s\n", c.ID(), c.Status(), c.Title())
		}
	}
}

// ---------------------------------------------------------------- claim / status changes

func cmdClaim(argv []string) {
	p := &args{a: argv}
	id, as, asJSON := "", "", false
	for p.more() {
		switch f := p.next(); f {
		case "--as":
			as = p.val(f)
		case "--json":
			asJSON = true
		default:
			if strings.HasPrefix(f, "-") {
				die(2, "claim: unknown option %s", f)
			}
			id = f
		}
	}
	s := openQueue()
	defer s.Lock()()
	sn := s.Load()
	var t *Task
	if id == "" {
		r := sn.ready()
		if len(r) == 0 {
			die(5, "nothing ready")
		}
		t = r[0]
	} else {
		t = sn.Lookup(id)
		switch t.Status() {
		case "in-progress":
			die(5, "%s already claimed by '%s'", t.ID(), t.Assignee())
		case "done", "rejected":
			die(5, "%s is %s", t.ID(), t.Status())
		}
	}
	t.Set("status", "in-progress")
	if as == "" {
		as = defaultAssignee()
	}
	if as != "" {
		t.Set("assignee", as)
	}
	s.Save(t)
	if asJSON {
		printJSON(sn.toJSON(t))
	} else {
		fmt.Println(t.ID())
	}
}

func setStatus(raw, status string) {
	if !inList(status, statuses) {
		die(2, "bad status '%s' (one of: %s)", status, strings.Join(statuses, " "))
	}
	s := openQueue()
	defer s.Lock()()
	sn := s.Load()
	t := sn.Lookup(raw)
	cur := t.Status()
	if status == "in-progress" && cur == "in-progress" {
		die(5, "%s already claimed by '%s'", t.ID(), t.Assignee())
	}
	if status == "done" {
		if open := sn.openChildren(t.ID()); len(open) > 0 {
			die(5, "%s has %d open subtask(s); finish or reject them first", t.ID(), len(open))
		}
	}
	t.Set("status", status)
	if status == "in-progress" && t.Assignee() == "" {
		if w := defaultAssignee(); w != "" {
			t.Set("assignee", w)
		}
	}
	s.Save(t)
	fmt.Printf("%s: %s -> %s\n", t.ID(), cur, status)
}

// ---------------------------------------------------------------- note / edit

func cmdNote(a []string) {
	if len(a) < 2 {
		die(2, "usage: qwer note <id> <text...|->")
	}
	text := strings.Join(a[1:], " ")
	if text == "-" {
		text = readStdin()
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		die(2, "empty note")
	}
	s := openQueue()
	defer s.Lock()()
	t := s.Load().Lookup(a[0])

	hasHeading := false
	for _, l := range strings.Split(t.Body, "\n") {
		if l == "## Notes" {
			hasHeading = true
		}
	}
	if !hasHeading {
		t.Body += "\n## Notes\n\n"
	} else if !strings.HasSuffix(t.Body, "\n") {
		t.Body += "\n"
	}
	who := ""
	if w := t.Assignee(); w != "" {
		who = " (" + w + ")"
	}
	for i, l := range strings.Split(text, "\n") {
		if i == 0 {
			t.Body += fmt.Sprintf("- %s%s: %s\n", now(), who, l)
		} else {
			t.Body += "  " + l + "\n"
		}
	}
	s.Save(t)
	fmt.Println("noted", t.ID())
}

func cmdEdit(argv []string) {
	if len(argv) < 2 {
		die(2, "usage: qwer edit <id> [--title T] [--priority P] [--assignee A] [--labels a,b] [--depends-on QW-1,QW-2] [--parent QW-1|none]")
	}
	s := openQueue()
	defer s.Lock()()
	sn := s.Load()
	t := sn.Lookup(argv[0])
	p := &args{a: argv[1:]}
	for p.more() {
		switch f := p.next(); f {
		case "--title":
			t.Set("title", oneLine(p.val(f)))
		case "--priority":
			v := p.val(f)
			if !inList(v, priorities) {
				die(2, "bad priority '%s'", v)
			}
			t.Set("priority", v)
		case "--assignee":
			t.Set("assignee", p.val(f))
		case "--labels":
			t.Set("labels", strings.Join(splitCSV(p.val(f)), ","))
		case "--depends-on":
			var ids []string
			for _, x := range splitCSV(p.val(f)) {
				id, ok := normID(x)
				if !ok {
					die(2, "bad task id: %s", x)
				}
				ids = append(ids, id)
			}
			t.Set("depends_on", strings.Join(ids, ","))
		case "--parent":
			v := p.val(f)
			if v == "" || v == "none" {
				t.Set("parent", "")
				break
			}
			id, ok := normID(v)
			if !ok {
				die(2, "bad task id: %s", v)
			}
			if sn.byID[id] == nil {
				die(4, "no such parent task: %s", id)
			}
			if sn.wouldCycle(t.ID(), id) {
				die(5, "%s is %s or one of its subtasks; that would make a cycle", id, t.ID())
			}
			t.Set("parent", id)
		default:
			die(2, "edit: unknown option %s", f)
		}
	}
	s.Save(t)
	fmt.Println("edited", t.ID())
}

// ---------------------------------------------------------------- tmux helpers

// cmdStatus prints a one-line summary for tmux status-right; silent without a queue.
func cmdStatus() {
	s, err := findQueue()
	if err != nil {
		return
	}
	var todo, wip, inbox int
	for _, t := range s.Load().Tasks {
		switch t.Status() {
		case "todo":
			todo++
		case "in-progress":
			wip++
		case "inbox":
			inbox++
		}
	}
	out := ""
	if inbox > 0 {
		out = fmt.Sprintf("inbox:%d ", inbox)
	}
	fmt.Printf("%stodo:%d wip:%d\n", out, todo, wip)
}

// cmdWatch is a live view for a tmux pane (open tasks only).
func cmdWatch(a []string) {
	secs := 2.0
	if len(a) > 0 {
		d, err := time.ParseDuration(a[0] + "s")
		if err != nil || d <= 0 {
			die(2, "watch: bad interval %q", a[0])
		}
		secs = d.Seconds()
	}
	s := openQueue()
	for {
		sn := s.Load()
		var open []*Task
		for _, t := range sn.Tasks {
			if !closed(t.Status()) {
				open = append(open, t)
			}
		}
		fmt.Print("\033[H\033[2J")
		fmt.Printf("qwer · %s · %s\n\n", s.Q, time.Now().Format("15:04:05"))
		printTasks(sn, sn.treeOrder(open), false, true)
		time.Sleep(time.Duration(secs * float64(time.Second)))
	}
}

// ---------------------------------------------------------------- manage

func cmdUpdate() {
	if sourceDir == "" || !isDir(filepath.Join(sourceDir, ".git")) {
		die(1, "this binary was not built from a git checkout; reinstall with: go install github.com/mrichins/qwer@latest")
	}
	for _, c := range [][]string{{"git", "-C", sourceDir, "pull", "--ff-only"}, {"make", "-C", sourceDir, "install"}} {
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			die(1, "%s failed: %v", c[0], err)
		}
	}
	if exe, err := os.Executable(); err == nil {
		if out, err := exec.Command(exe, "version").Output(); err == nil {
			fmt.Printf("qwer %s", out)
		}
	}
}

func cmdDoctor() int {
	ok := true
	exe, _ := os.Executable()
	fmt.Printf("qwer %s  binary: %s\n", version, exe)
	for _, t := range []string{"git", "tmux"} {
		if p, err := exec.LookPath(t); err == nil {
			fmt.Printf("  ok   %s (%s)\n", t, p)
		} else if t == "git" {
			fmt.Println("  MISSING git")
			ok = false
		} else {
			fmt.Println("  --   tmux (optional)")
		}
	}
	s, err := findQueue()
	if err != nil {
		fmt.Println("  --   no queue here (qwer init)")
		return 0
	}
	fmt.Printf("  ok   queue: %s (%d tasks)\n", s.Q, len(s.Load().Tasks))
	lock := filepath.Join(s.Q, ".lock")
	if isDir(lock) {
		b, _ := os.ReadFile(filepath.Join(lock, "pid"))
		var pid int
		fmt.Sscanf(strings.TrimSpace(string(b)), "%d", &pid)
		if pid > 0 && processAlive(pid) {
			fmt.Printf("  ..   lock held by running pid %d\n", pid)
		} else {
			fmt.Printf("  WARN stale lock at %s (pid %d gone); remove with: rm -rf %s\n", lock, pid, lock)
			ok = false
		}
	}
	if !ok {
		return 1
	}
	return 0
}
