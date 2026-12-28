#!/bin/sh
# Media control for whichever player is running, Spotify first, then Music.
#   media.sh status      -> title, artist, state (playing|paused) on three lines
#   media.sh playpause | next | previous
case "$1" in
  next) cmd="next track" ;;
  previous) cmd="previous track" ;;
  playpause) cmd="playpause" ;;
  status) cmd="" ;;
  *) echo "usage: media.sh status|playpause|next|previous" >&2; exit 2 ;;
esac
for app in Spotify Music; do
  pgrep -xq "$app" || continue
  if [ -n "$cmd" ]; then
    osascript -e "tell application \"$app\" to $cmd"
    exit 0
  fi
  out=$(osascript -e "tell application \"$app\"" \
    -e 'if player state is stopped then return ""' \
    -e 'return (name of current track) & linefeed & (artist of current track) & linefeed & (player state as text)' \
    -e 'end tell' 2>/dev/null)
  if [ -n "$out" ]; then
    echo "$out"
    exit 0
  fi
done
[ -z "$cmd" ] && printf 'no music\nopen a player\nstopped\n'
exit 0
