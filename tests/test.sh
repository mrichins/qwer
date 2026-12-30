#!/usr/bin/env bash
# Black-box CLI tests. Run via `make test`, or: QWER_BIN=bin/qwer bash tests/test.sh
set -uo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
Q=${QWER_BIN:-$here/bin/qwer}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
REAL_HOME=$HOME
export HOME=$tmp/home; mkdir -p "$HOME"
unset TMUX QWER_AGENT QWER_DIR
pass=0; fail=0

ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1"; }
eq() { if [ "$2" = "$3" ]; then ok; else bad "$1: want '$3' got '$2'"; fi; }
rc() { "$@" >/dev/null 2>&1; echo $?; }

# --- outside any queue
cd "$tmp"
eq "no queue exits 3" "$(rc "$Q" list)" 3
eq "status silent without queue" "$("$Q" status; echo $?)" 0

# --- local queue
mkdir proj && cd proj
"$Q" init --local >/dev/null
eq "init idempotent" "$(rc "$Q" init --local)" 0
a=$("$Q" add "First: task with 'quotes' and \"dq\"" -p high)
b=$("$Q" add "Second" -d "$a" -s todo -l backend)
c=$("$Q" add "Third" -s todo -p low)
eq "ids" "$a $b $c" "QW-0001 QW-0002 QW-0003"
eq "inbox not ready" "$("$Q" ready | wc -l | tr -d ' ')" 1
eq "ready is only unblocked todo" "$("$Q" ready | awk '{print $1}')" "QW-0003"
"$Q" move 1 todo >/dev/null
eq "priority orders ready" "$("$Q" ready | awk '{print $1}' | tr '\n' ' ')" "QW-0001 QW-0003 "
eq "dep blocks" "$("$Q" ready | grep -c QW-0002)" 0
"$Q" claim QW-0001 --as alice >/dev/null
eq "double claim exit 5" "$(rc "$Q" claim QW-0001)" 5
eq "assignee set" "$("$Q" list -a alice | awk '{print $1}')" "QW-0001"
"$Q" done 1 >/dev/null
eq "done unblocks dependent" "$("$Q" ready | awk '{print $1}' | tr '\n' ' ')" "QW-0002 QW-0003 "
eq "missing dep blocks" "$("$Q" add x -s todo -d 99 >/dev/null; "$Q" ready | grep -c 'x$')" 0
eq "bad status" "$(rc "$Q" move 2 nope)" 2
eq "bad id" "$(rc "$Q" show zzz)" 2
eq "unknown id" "$(rc "$Q" show 77)" 4

# --- notes + edit
"$Q" note 2 "line one
line two" >/dev/null
"$Q" note 2 "another" >/dev/null
eq "notes heading once" "$(grep -c '^## Notes$' .qwer/tasks/QW-0002-*.md)" 1
eq "notes count" "$(grep -c '^- 20' .qwer/tasks/QW-0002-*.md)" 2
"$Q" edit 2 --title "Renamed: with colon" --priority high --labels a,b >/dev/null
eq "edit title" "$("$Q" show 2 --json | grep -o '"title":"[^"]*"')" '"title":"Renamed: with colon"'

# --- json validity
js=$("$Q" list --json)
if command -v python3 >/dev/null; then
  eq "json parses" "$(printf %s "$js" | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))')" "$("$Q" list | wc -l | tr -d ' ')"
  eq "json body keeps notes" "$("$Q" show 2 --json | python3 -c 'import json,sys; print("line two" in json.load(sys.stdin)["body"])')" True
  eq "json special chars" "$("$Q" show 1 --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["title"])')" "First: task with 'quotes' and \"dq\""
fi

# --- subtasks
cd "$tmp" && mkdir sub && cd sub && "$Q" init --local >/dev/null
P=$("$Q" add "Parent" -s todo)
eq "parent ready alone" "$("$Q" ready | awk '{print $1}')" "$P"
"$Q" claim "$P" --as boss >/dev/null
C1=$("$Q" add "child one" --parent "$P")
eq "child defaults to todo" "$("$Q" show "$C1" --json | grep -o '"status":"[^"]*"')" '"status":"todo"'
C2=$("$Q" add "child two" --parent "$P" -p high)
G=$("$Q" add "grandchild" --parent "$C1")
eq "split makes 2" "$("$Q" split "$P" "s1" "s2" | wc -l | tr -d ' ')" 2
eq "tree indents children" "$("$Q" list | awk -v p="$P" '$1==p{f=1} f' | sed -n '2p' | grep -c '  child one')" 1
eq "grandchild double indent" "$("$Q" list | grep -c '    grandchild')" 1
eq "parent not done with open kids" "$(rc "$Q" done "$P")" 5
eq "parent not handed out" "$("$Q" ready | grep -c "$P")" 0
eq "ready offers leaf not parent of leaf" "$("$Q" ready | grep -c "$C1")" 0
eq "ready offers grandchild" "$("$Q" ready | grep -c "$G")" 1
eq "cycle refused" "$(rc "$Q" edit "$P" --parent "$G")" 5
eq "self parent refused" "$(rc "$Q" edit "$P" --parent "$P")" 5
eq "missing parent" "$(rc "$Q" add x --parent 999)" 4
eq "json children" "$("$Q" show "$P" --json | python3 -c 'import json,sys; d=json.load(sys.stdin); print(len(d["children"]), d["children_closed"])')" "4 0"
"$Q" done "$G" >/dev/null; "$Q" done "$C1" >/dev/null; "$Q" done "$C2" >/dev/null
for k in $("$Q" show "$P" --json | python3 -c 'import json,sys; print(" ".join(json.load(sys.stdin)["children"]))'); do "$Q" reject "$k" >/dev/null 2>&1 || true; done
eq "rejected children count as closed" "$(rc "$Q" done "$P")" 0
eq "show lists subtasks" "$("$Q" show "$P" | grep -c '^## Subtasks (4/4 closed)')" 1
eq "child of done parent refused" "$(rc "$Q" add late --parent "$P")" 5
"$Q" edit "$P" --parent none >/dev/null
eq "parent cleared" "$("$Q" show "$P" --json | grep -o '"parent":"[^"]*"')" '"parent":""'

# --- concurrent claims: 8 racers, 3 ready tasks -> exactly 3 distinct winners
cd "$tmp" && mkdir race && cd race && "$Q" init --local >/dev/null
for i in 1 2 3; do "$Q" add "t$i" -s todo >/dev/null; done
for i in 1 2 3 4 5 6 7 8; do ("$Q" claim --as "w$i" >"$tmp/claim.$i" 2>/dev/null) & done
wait
won=$(cat "$tmp"/claim.* | sort)
eq "3 winners" "$(printf %s "$won" | grep -c QW)" 3
eq "winners distinct" "$(printf %s "$won" | sort -u | grep -c QW)" 3
eq "nothing left ready" "$(rc "$Q" claim)" 5

# --- concurrent adds never share an id
cd "$tmp" && mkdir adds && cd adds && "$Q" init --local >/dev/null
for i in 1 2 3 4 5 6 7 8 9 10; do ("$Q" add "n$i" >"$tmp/add.$i") & done
wait
eq "unique ids" "$(cat "$tmp"/add.* | sort -u | wc -l | tr -d ' ')" 10

# --- id never reused after delete of newest
rm .qwer/tasks/QW-0010-*.md
eq "no id reuse" "$("$Q" add again)" QW-0011

# --- stale lock is stolen
mkdir .qwer/.lock && echo 999999 >.qwer/.lock/pid
eq "stale lock stolen" "$(rc "$Q" add after-stale)" 0

# --- git worktrees share the default queue
cd "$tmp" && mkdir repo && cd repo
git init -q . && git -c user.email=t@t -c user.name=t commit -q --allow-empty -m init
"$Q" init >/dev/null
"$Q" add "shared" -s todo >/dev/null
git worktree add -q ../wt -b feat
cd ../wt
eq "worktree sees queue" "$("$Q" ready | awk '{print $1}')" "QW-0001"
"$Q" claim --as wt-agent >/dev/null
cd ../repo
eq "main sees worktree claim" "$("$Q" list -s in-progress | awk '{print $1}')" "QW-0001"
eq "nothing committed" "$(git status --porcelain | wc -l | tr -d ' ')" 0

# --- status line + QWER_DIR
eq "status line" "$("$Q" status)" "todo:0 wip:1"
eq "QWER_DIR override" "$(cd / && QWER_DIR="$(cd "$tmp/repo" && "$Q" path)" "$Q" list | awk '{print $1}')" "QW-0001"

# --- guide, doctor, install
eq "guide" "$(rc "$Q" guide)" 0
eq "doctor" "$(rc "$Q" doctor)" 0
HOME=$REAL_HOME make -s -C "$here" install BINDIR="$tmp/bin" >/dev/null
eq "make install works" "$("$tmp/bin/qwer" version)" "$("$Q" version)"

echo "passed=$pass failed=$fail"
[ "$fail" = 0 ]
