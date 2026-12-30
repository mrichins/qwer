# qwer.sh — source this from ~/.zshrc or ~/.bashrc (asdf-style):
#   . "$HOME/.qwer/qwer.sh"        # or wherever you cloned it
# Adds bin/ to PATH and registers tab completion.

_qwer_dir="$(cd "$(dirname "${BASH_SOURCE[0]:-${(%):-%x}}")" && pwd)"
case ":$PATH:" in *":$_qwer_dir/bin:"*) ;; *) export PATH="$_qwer_dir/bin:$PATH" ;; esac
unset _qwer_dir

_qwer_cmds="init add list ready show split claim move done reject note edit status watch path guide update doctor version help"

if [ -n "${BASH_VERSION:-}" ]; then
  complete -W "$_qwer_cmds" qwer
elif [ -n "${ZSH_VERSION:-}" ] && (( $+functions[compdef] )); then
  _qwer() { _arguments "1:command:($_qwer_cmds)" '*::arg:_files'; }
  compdef _qwer qwer
fi
