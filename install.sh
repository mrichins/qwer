#!/usr/bin/env bash
# Symlink bin/qwer into a directory on PATH. Does not touch shell rc files.
#   ./install.sh               -> ~/.local/bin/qwer
#   BINDIR=/x/bin ./install.sh
#   ./install.sh --uninstall
set -euo pipefail
root=$(cd "$(dirname "$0")" && pwd)
bindir=${BINDIR:-$HOME/.local/bin}
if [ "${1:-}" = --uninstall ]; then
  [ -L "$bindir/qwer" ] && rm "$bindir/qwer" && echo "removed $bindir/qwer"
  exit 0
fi
mkdir -p "$bindir"
ln -sfn "$root/bin/qwer" "$bindir/qwer"
echo "linked $bindir/qwer -> $root/bin/qwer"
case ":$PATH:" in *":$bindir:"*) ;; *) echo "note: $bindir is not on PATH" ;; esac
