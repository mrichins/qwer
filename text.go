package main

import "fmt"

const guideText = `# Task queue (qwer)

Shared work list for agents and humans. Always go through the ` + "`qwer`" + ` CLI.

    qwer ready --json          # unblocked, unclaimed work (status todo), best first
    qwer claim                 # atomically take the next ready task; prints its id (exit 5 = none)
    qwer claim QW-0007         # take a specific task (exit 5 = already claimed / finished)
    qwer show QW-0007          # full task; --json for machine reading
    qwer note QW-0007 "text"   # append a timestamped note as you learn things
    qwer done QW-0007          # finish it, once verified
    qwer add "title" -p high -l backend -d QW-0003   # file new work (lands in inbox)
    qwer split QW-0007 "step one" "step two"         # break your task into subtasks (they land in todo)
    qwer add "step" --parent QW-0007                 # or add one subtask at a time
    qwer move QW-0009 todo     # triage inbox -> todo so it becomes ready

Rules: claim before you touch files; one task per claim; note decisions as you go;
` + "`done`" + ` only when the work is verified. Splitting your task: keep the parent in-progress,
split it, then claim and finish the subtasks (a parent with open subtasks cannot be ` + "`done`" + `
and is not handed out by ` + "`ready`/`claim`" + `). Subtasks may be split further.
Statuses: inbox todo in-progress done rejected.
A task is ready when it is ` + "`todo`" + `, every depends_on task is ` + "`done`" + `, and it has no open subtasks.
Exit codes: 0 ok, 1 error, 2 usage, 3 no queue, 4 not found, 5 conflict / nothing ready.
`

func usageText() string {
	return fmt.Sprintf(`qwer %s — file-based task queue for coding agents

queue:   init [--local|--shared]   path   guide
tasks:   add <title> [opts]   split <id> <titles...>   list [--json]   ready [--json]   show <id>   edit <id> [opts]
work:    claim [id]   move <id> <status>   done <id>   reject <id>   note <id> <text|->
tmux:    watch [secs]   status
manage:  update   doctor   version   completion bash|zsh

Queue discovery: $QWER_DIR, then a .qwer/ walking up (stops at $HOME), then the repo's git
common dir (shared by every worktree). 'qwer init' defaults to the git-common-dir queue.
`, version)
}

const commandList = "init add list ready show split claim move done reject note edit status watch path guide completion update doctor version help"

func cmdCompletion(a []string) {
	if len(a) != 1 {
		die(2, "usage: qwer completion bash|zsh")
	}
	switch a[0] {
	case "bash":
		fmt.Printf("complete -W %q qwer\n", commandList)
	case "zsh":
		fmt.Printf(`_qwer() { _arguments "1:command:(%s)" '*::arg:_files'; }
if (( $+functions[compdef] )); then compdef _qwer qwer; fi
`, commandList)
	default:
		die(2, "completion: unknown shell %q (bash or zsh)", a[0])
	}
}
