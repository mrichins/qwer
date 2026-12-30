package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestNormID(t *testing.T) {
	for in, want := range map[string]string{"3": "QW-0003", "qw-3": "QW-0003", "QW-0012": "QW-0012", " 7 ": "QW-0007", "QW-12345": "QW-12345"} {
		if got, ok := normID(in); !ok || got != want {
			t.Errorf("normID(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "x", "QW-", "QW-1a", "-3"} {
		if _, ok := normID(bad); ok {
			t.Errorf("normID(%q) should fail", bad)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Fix: the login!!":  "fix-the-login",
		"!!!":               "task",
		"  Hello   World  ": "hello-world",
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q want %q", in, got, want)
		}
	}
	if got := slugify("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbb"); len(got) > 40 || got[len(got)-1] == '-' {
		t.Errorf("slug not trimmed: %q", got)
	}
}

func TestTaskRoundTripKeepsUnknownLinesAndBody(t *testing.T) {
	src := "---\nid: QW-0001\ntitle: a: b\nweird line\nextra: keep\nstatus: todo\n---\n\nbody\n\n## Notes\n\n- x\n"
	p := filepath.Join(t.TempDir(), "QW-0001-a.md")
	os.WriteFile(p, []byte(src), 0o644)
	task, err := parseTask(p)
	if err != nil {
		t.Fatal(err)
	}
	if task.Title() != "a: b" {
		t.Errorf("title = %q", task.Title())
	}
	task.Set("status", "done")
	task.Set("parent", "QW-0009")
	want := "---\nid: QW-0001\ntitle: a: b\nweird line\nextra: keep\nstatus: done\nparent: QW-0009\n---\n\nbody\n\n## Notes\n\n- x\n"
	if got := string(task.Bytes()); got != want {
		t.Errorf("round trip:\n%q\nwant\n%q", got, want)
	}
}

func TestParseRejectsBrokenFrontmatter(t *testing.T) {
	d := t.TempDir()
	for name, body := range map[string]string{"a": "no frontmatter\n", "b": "---\nid: x\n"} {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := parseTask(p); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func mk(id, parent, status string) *Task {
	task := &Task{}
	task.Set("id", id)
	task.Set("parent", parent)
	task.Set("status", status)
	return task
}

func TestTreeOrderIsNumericAndKeepsFamiliesTogether(t *testing.T) {
	sn := newSnap([]*Task{
		mk("QW-0002", "", "todo"), mk("QW-10000", "QW-0002", "todo"),
		mk("QW-9999", "QW-0002", "todo"), mk("QW-0001", "", "todo"), mk("QW-0003", "QW-0001", "todo"),
	})
	var got []string
	for _, x := range sn.treeOrder(sn.Tasks) {
		got = append(got, x.ID())
	}
	want := []string{"QW-0001", "QW-0003", "QW-0002", "QW-9999", "QW-10000"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v want %v", got, want)
		}
	}
}

func TestCycleDetection(t *testing.T) {
	sn := newSnap([]*Task{mk("QW-0001", "", "todo"), mk("QW-0002", "QW-0001", "todo"), mk("QW-0003", "QW-0002", "todo")})
	if !sn.wouldCycle("QW-0001", "QW-0003") || !sn.wouldCycle("QW-0001", "QW-0001") {
		t.Error("cycle not detected")
	}
	if sn.wouldCycle("QW-0003", "QW-0001") {
		t.Error("false cycle")
	}
}

func TestReadyRules(t *testing.T) {
	dep := mk("QW-0002", "", "todo")
	blocked := mk("QW-0003", "", "todo")
	blocked.Set("depends_on", "QW-0002")
	missing := mk("QW-0004", "", "todo")
	missing.Set("depends_on", "QW-0099")
	parent := mk("QW-0005", "", "todo")
	kid := mk("QW-0006", "QW-0005", "todo")
	hi := mk("QW-0007", "", "todo")
	hi.Set("priority", "high")
	sn := newSnap([]*Task{dep, blocked, missing, parent, kid, hi})
	var got []string
	for _, x := range sn.ready() {
		got = append(got, x.ID())
	}
	want := []string{"QW-0007", "QW-0002", "QW-0006"}
	if len(got) != len(want) {
		t.Fatalf("ready = %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ready = %v want %v", got, want)
		}
	}
}

func TestJSONDoesNotEscapeHTMLAndUsesEmptyArrays(t *testing.T) {
	task := mk("QW-0001", "", "todo")
	task.Set("title", "a <b> & c")
	sn := newSnap([]*Task{task})
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(sn.toJSON(task))
	s := buf.String()
	if !bytes.Contains(buf.Bytes(), []byte(`"title":"a <b> & c"`)) || !bytes.Contains(buf.Bytes(), []byte(`"children":[]`)) || !bytes.Contains(buf.Bytes(), []byte(`"labels":[]`)) {
		t.Errorf("unexpected json: %s", s)
	}
}
