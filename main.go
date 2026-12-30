// qwer — queue work engineer reporting: a file-based task queue for coding agents.
// One markdown file per task, no daemon, standard library only.
package main

import (
	"fmt"
	"os"
)

var (
	version = "0.2.0"
	// sourceDir is the checkout this binary was built from (set with -ldflags -X
	// by the Makefile) so `qwer update` knows where to pull and rebuild.
	sourceDir = ""
)

// cliError aborts the command with a message and exit code. Commands raise it
// with die(); run() recovers it after deferred cleanups (like releasing the
// queue lock) have run.
type cliError struct {
	code int
	msg  string
}

// Exit codes: 0 ok, 1 error, 2 usage, 3 no queue, 4 not found, 5 conflict/nothing ready.
func die(code int, format string, a ...any) {
	panic(cliError{code, fmt.Sprintf(format, a...)})
}

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) (code int) {
	defer func() {
		if r := recover(); r != nil {
			ce, ok := r.(cliError)
			if !ok {
				panic(r)
			}
			if ce.msg != "" {
				fmt.Fprintln(os.Stderr, "qwer: "+ce.msg)
			}
			code = ce.code
		}
	}()

	cmd := "help"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "init":
		cmdInit(args)
	case "add":
		cmdAdd(args)
	case "list", "ls":
		cmdList(args)
	case "ready":
		cmdReady(args)
	case "show":
		cmdShow(args)
	case "claim":
		cmdClaim(args)
	case "move":
		if len(args) != 2 {
			die(2, "usage: qwer move <id> <status>")
		}
		setStatus(args[0], args[1])
	case "done":
		if len(args) != 1 {
			die(2, "usage: qwer done <id>")
		}
		setStatus(args[0], "done")
	case "reject":
		if len(args) != 1 {
			die(2, "usage: qwer reject <id>")
		}
		setStatus(args[0], "rejected")
	case "split":
		cmdSplit(args)
	case "note":
		cmdNote(args)
	case "edit":
		cmdEdit(args)
	case "status":
		cmdStatus()
	case "watch":
		cmdWatch(args)
	case "path":
		fmt.Println(openQueue().Q)
	case "guide":
		fmt.Print(guideText)
	case "completion":
		cmdCompletion(args)
	case "update":
		cmdUpdate()
	case "doctor":
		return cmdDoctor()
	case "version", "-v", "--version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Print(usageText())
	default:
		fmt.Fprint(os.Stderr, usageText())
		die(2, "unknown command: %s", cmd)
	}
	return 0
}
