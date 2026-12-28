#!/bin/sh
# Prints the working directory of the front Terminal tab's shell.
tty=$(osascript -e 'tell application "Terminal" to tty of selected tab of front window' 2>/dev/null)
[ -n "$tty" ] || exit 1
pid=$(ps -t "${tty#/dev/}" -o pid=,comm= | awk '{n=$2; sub(/.*\//,"",n); sub(/^-/,"",n); if (n ~ /^(zsh|bash|fish|sh)$/) p=$1} END {print p}')
[ -n "$pid" ] || exit 1
lsof -a -d cwd -p "$pid" -Fn 2>/dev/null | sed -n 's/^n//p' | head -1
