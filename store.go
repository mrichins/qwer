package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Store is a queue directory: <Q>/tasks/QW-0001-slug.md plus .lock, .last and .tmp.* files.
type Store struct{ Q string }

func gitCommonDir() string {
	out, err := exec.Command("git", "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	d := strings.TrimSpace(string(out))
	if d == "" {
		return ""
	}
	abs, err := filepath.Abs(d)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// findQueue discovers the queue: $QWER_DIR, then a .qwer/ walking up (stopping at
// $HOME), then the repository's git common dir, which every worktree shares.
func findQueue() (*Store, error) {
	if d := os.Getenv("QWER_DIR"); d != "" {
		if !isDir(filepath.Join(d, "tasks")) {
			die(3, "QWER_DIR=%s has no tasks/ directory", d)
		}
		return &Store{d}, nil
	}
	home := os.Getenv("HOME")
	dir, _ := os.Getwd()
	for {
		if isDir(filepath.Join(dir, ".qwer", "tasks")) {
			return &Store{filepath.Join(dir, ".qwer")}, nil
		}
		parent := filepath.Dir(dir)
		if dir == home || parent == dir {
			break
		}
		dir = parent
	}
	if g := gitCommonDir(); g != "" && isDir(filepath.Join(g, "qwer", "tasks")) {
		return &Store{filepath.Join(g, "qwer")}, nil
	}
	return nil, fmt.Errorf("no queue here; run 'qwer init'")
}

func openQueue() *Store {
	s, err := findQueue()
	if err != nil {
		die(3, "%s", err)
	}
	return s
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// Lock serialises writers with an atomic mkdir lock and returns its release
// function. A lock left by a dead process is stolen.
func (s *Store) Lock() func() {
	dir := filepath.Join(s.Q, ".lock")
	for n := 0; ; n++ {
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			die(1, "lock: %v", err)
		}
		if b, e := os.ReadFile(filepath.Join(dir, "pid")); e == nil {
			if pid, _ := strconv.Atoi(strings.TrimSpace(string(b))); pid > 0 && !processAlive(pid) {
				os.RemoveAll(dir)
				continue
			}
		} else if fi, e := os.Stat(dir); e == nil && time.Since(fi.ModTime()) > 10*time.Second {
			os.RemoveAll(dir) // owner died between mkdir and writing its pid
			continue
		}
		if n > 400 {
			die(1, "timed out waiting for %s (qwer doctor can help)", dir)
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		os.RemoveAll(dir)
		os.Exit(130)
	}()
	return func() {
		signal.Stop(sig)
		os.RemoveAll(dir)
	}
}

var taskFile = regexp.MustCompile(`^QW-\d+.*\.md$`)

// Load reads every task. A file that cannot be parsed is reported and skipped,
// so one bad file does not hide the rest of the queue.
func (s *Store) Load() *Snap {
	entries, err := os.ReadDir(filepath.Join(s.Q, "tasks"))
	if err != nil {
		die(1, "%v", err)
	}
	var tasks []*Task
	for _, e := range entries {
		if e.IsDir() || !taskFile.MatchString(e.Name()) {
			continue
		}
		t, err := parseTask(filepath.Join(s.Q, "tasks", e.Name()))
		if err != nil {
			fmt.Fprintln(os.Stderr, "qwer: skipping", err)
			continue
		}
		if t.ID() == "" {
			if id, ok := normID(strings.SplitN(strings.TrimSuffix(e.Name(), ".md"), "-", 3)[1]); ok {
				t.Set("id", id)
			}
		}
		tasks = append(tasks, t)
	}
	return newSnap(tasks)
}

func (s *Store) writeAtomic(path string, data []byte) {
	tmp, err := os.CreateTemp(s.Q, ".tmp.*")
	if err != nil {
		die(1, "%v", err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		die(1, "write %s: %v %v", path, werr, cerr)
	}
	os.Chmod(tmp.Name(), 0o644)
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		die(1, "%v", err)
	}
}

func (s *Store) Save(t *Task) { s.writeAtomic(t.Path, t.Bytes()) }

var leadingID = regexp.MustCompile(`^QW-(\d+)`)

// nextNum hands out max(existing ids, last issued)+1, so deleting the newest task
// never causes its id to be reused. Call with the lock held.
func (s *Store) nextNum() int {
	max := 0
	if entries, err := os.ReadDir(filepath.Join(s.Q, "tasks")); err == nil {
		for _, e := range entries {
			if m := leadingID.FindStringSubmatch(e.Name()); m != nil {
				if n, _ := strconv.Atoi(m[1]); n > max {
					max = n
				}
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.Q, ".last")); err == nil {
		if n, _ := strconv.Atoi(strings.TrimSpace(string(b))); n > max {
			max = n
		}
	}
	max++
	os.WriteFile(filepath.Join(s.Q, ".last"), []byte(strconv.Itoa(max)+"\n"), 0o644)
	return max
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

func defaultAssignee() string {
	if v := os.Getenv("QWER_AGENT"); v != "" {
		return v
	}
	if os.Getenv("TMUX") != "" {
		if _, err := exec.LookPath("tmux"); err == nil {
			args := []string{"display-message", "-p"}
			if p := os.Getenv("TMUX_PANE"); p != "" {
				args = append(args, "-t", p)
			}
			args = append(args, "#S:#I.#P")
			if out, err := exec.Command("tmux", args...).Output(); err == nil {
				return strings.TrimSpace(string(out))
			}
		}
	}
	return ""
}
