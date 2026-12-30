# qwer — queue work engineer reporting

A file-based task queue for coding agents running in tmux. Pure bash (3.2+), no daemon, no build.
Inspired by [tq](https://github.com/fmartingr/taskqueue); written from its documented behavior, no code shared.

## Install (asdf-style)

    git clone https://github.com/mrichins/qwer.git ~/.qwer
    echo '. "$HOME/.qwer/qwer.sh"' >> ~/.zshrc      # PATH + completion
    # or: ./install.sh   (symlinks into ~/.local/bin, edits no rc files)

Manage it: `qwer update` (git pull), `qwer doctor`, `qwer version`, `./install.sh --uninstall`.

## Use

    qwer init                      # in a repo: queue in the git common dir, shared by all worktrees, never committed
    qwer init --local              # or an in-repo .qwer/ (commit it, or don't)
    qwer add "Fix login" -p high -l backend -d QW-0003
    qwer move QW-0004 todo         # triage inbox -> todo; only `todo` tasks are ever "ready"
    qwer claim                     # atomically take the next ready task (agents: use this)
    qwer note QW-0004 "found the cause"; qwer done QW-0004
    qwer guide                     # paste/include this in CLAUDE.md or AGENTS.md

tmux: `qwer watch` in a pane; `set -g status-right '#(qwer status)'` for `todo:3 wip:1`.
Assignee defaults to `$QWER_AGENT`, else the tmux `session:window.pane`.

Tasks are markdown with frontmatter at `<queue>/tasks/QW-0001-slug.md`. Exit codes: 0 ok, 1 error,
2 usage, 3 no queue, 4 not found, 5 conflict/nothing ready. Tests: `bash tests/test.sh`.
