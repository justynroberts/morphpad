#!/bin/sh
# Git state of the front Terminal tab's working directory.
# Prints three lines: branch, summary, state (clean|dirty|none).
none() { printf 'git\n%s\nnone\n' "$1"; exit 0; }
tty=$(osascript -e 'tell application "Terminal" to tty of selected tab of front window' 2>/dev/null)
[ -n "$tty" ] || none "no terminal"
pid=$(ps -t "${tty#/dev/}" -o pid=,comm= | awk '{n=$2; sub(/.*\//,"",n); sub(/^-/,"",n); if (n ~ /^(zsh|bash|fish|sh)$/) p=$1} END {print p}')
[ -n "$pid" ] || none "no shell"
dir=$(lsof -a -d cwd -p "$pid" -Fn 2>/dev/null | sed -n 's/^n//p' | head -1)
cd "$dir" 2>/dev/null || none "no dir"
branch=$(git symbolic-ref --short -q HEAD 2>/dev/null || git rev-parse --short HEAD 2>/dev/null)
[ -n "$branch" ] || none "not a repo"
n=$(git status --porcelain 2>/dev/null | wc -l | tr -d ' ')
if [ "$n" = 0 ]; then
  printf '%s\nclean\nclean\n' "$branch"
else
  printf '%s\n%s changed\ndirty\n' "$branch" "$n"
fi
