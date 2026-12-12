# interactive bash/zsh で共有する alias。

# 日常操作向けの短縮 alias。
alias -- claude='nix build "$HOME/.claude/env" -o "${XDG_STATE_HOME:-$HOME/.local/state}/claude-env"; PATH="${XDG_STATE_HOME:-$HOME/.local/state}/claude-env/bin:$PATH" claude'
alias -- codex='nix build "${CODEX_HOME:-$HOME/.codex}/env" -o "${XDG_STATE_HOME:-$HOME/.local/state}/codex-env"; PATH="${XDG_STATE_HOME:-$HOME/.local/state}/codex-env/bin:$PATH" codex --no-daemon'
alias -- df='df -h'
alias -- du='du -h'
alias -- egrep='grep -E --color=auto'
alias -- fgrep='grep -F --color=auto'
alias -- grep='grep --color=auto'
alias -- herdr-stop='herdr server stop'
alias -- la='ls -a'
alias -- ll='ls -la'
alias -- ls='ls --color=auto -F'
alias -- nano='nano -Suwik'
alias -- netstat='netstat -antup'
alias -- ps='ps ux'
alias -- psgrep='ps aux | grep -v grep | grep --color=auto'
alias -- su='su -l'
