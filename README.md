# qwer — queue work engineer reporting

A file-based task queue for coding agents running in tmux. One static Go binary, standard library
only, no daemon. Inspired by [tq](https://github.com/fmartingr/taskqueue); written from its
documented behavior, no code shared.

## Install

    git clone https://github.com/mrichins/qwer.git ~/.qwer && make -C ~/.qwer install   # -> ~/.local/bin/qwer
    # or: go install github.com/mrichins/qwer@latest

    eval "$(qwer completion zsh)"      # or: bash  (add to your rc file)

Manage it: `qwer update` (git pull + rebuild), `qwer doctor`, `qwer version`, `make uninstall`.
Needs Go 1.21+ to build; the installed binary has no runtime dependencies (git and tmux are optional).

## Use

    qwer init                      # in a repo: queue in the git common dir, shared by all worktrees, never committed
    qwer init --local              # or an in-repo .qwer/ (commit it, or don't)
    qwer add "Fix login" -p high -l backend -d QW-0003
    qwer split QW-0004 "write code" "write tests"   # subtasks; a parent can't finish while any are open
    qwer move QW-0004 todo         # triage inbox -> todo; only `todo` tasks are ever "ready"
    qwer claim                     # atomically take the next ready task (agents: use this)
    qwer note QW-0004 "found the cause"; qwer done QW-0004
    qwer guide                     # paste/include this in CLAUDE.md or AGENTS.md

tmux: `qwer watch` in a pane; `set -g status-right '#(qwer status)'` for `todo:3 wip:1`.
Assignee defaults to `$QWER_AGENT`, else the tmux `session:window.pane`.

Tasks are markdown with frontmatter at `<queue>/tasks/QW-0001-slug.md`. Exit codes: 0 ok, 1 error,
2 usage, 3 no queue, 4 not found, 5 conflict/nothing ready. `--json` on list, ready, show, claim.

## Develop

    make test      # go vet, go test, then the black-box CLI suite in tests/test.sh
    make build     # bin/qwer

## License

MIT, see [LICENSE](LICENSE).
