# morphpad

A context aware macro pad for the Mac. A small Go daemon watches which app and
window you're in, pushes the matching key layout to a CYD touchscreen over USB
serial, and runs the macro when you tap a key.

The screen is four big icon tiles per page, with back, menu and forward buttons
underneath. Layouts with more than four keys spill onto further pages. The menu
button lists every layout so you can pin one and stop it following focus; pick
`auto` in the menu to go back.

Tiles can be live. A key with a `live` block shows real state (the time, the
track that's playing, the git branch of your front Terminal tab, battery, mute)
and restyles itself when that state changes, so a mute key turns red when
you're muted. Only the layout on screen is polled.

The pad is deliberately dumb. It draws what it's told and reports touches. All
the logic, layouts and macros live in one config file on the Mac, so changing a
layout never means reflashing.

    Mac                                         CYD
    focus watcher (AX) -> resolve layout  --->  draw grid
    run macro (keys/type/shell/...)       <---  {"t":"press","i":4}

## Try it without hardware

    make sim        # tab 1: fake pad drawn in the terminal
    make run-sim    # tab 2: the daemon

Switch between Terminal, vim in Terminal, an ssh session and any other app and
watch the layout change. The sim shows every page at once. Type a key number and
Return to press it, or `m` for the menu button.
Add `-dry-run` to the daemon to log actions instead of firing them.

## Permissions

The daemon needs Accessibility (System Settings > Privacy & Security >
Accessibility) to read window titles and post keystrokes. Two things that bite:

- Launched from a terminal, macOS attributes it to that terminal app, so the
  terminal is what needs the permission.
- Run as a launchd agent, the binary itself needs it, and an unsigned binary
  loses the grant on every rebuild. Sign it with a stable identity.

Without the permission it still tracks the frontmost app, but titles come back
empty and key presses are silently dropped by macOS.

## Flash the pad

    make flash-cyd        # ESP32-2432S028R, 320x240
    make flash-guition    # Guition ESP32-4848S040, 480x480

Then `make run`. Port `auto` picks the first USB serial device. Opening the port
resets most ESP32 boards, so expect a second or so before the first layout shows.
Serial runs at 230400.

Other CYD variants: add a block to `firmware/src/board.hpp` and an env to
`platformio.ini`. Nothing else is resolution specific.

## Wireless

The pad can talk over WiFi instead of the cable. Provision it once over USB:

    ./morphpad wifi -ssid "YourNetwork"     # prompts for the password

The credentials go straight to the pad's flash, not into the config file. Then
set `"port": "auto,tcp:morphpad.local:7791"`: USB when it's plugged into the
Mac, WiFi otherwise. `./morphpad wifi -forget` goes back to USB only.

Things that bite:

- 2.4GHz only, and the Mac and pad have to see each other. Guest networks,
  client isolation and some VPNs block that.
- The link is unauthenticated. The pad can only ever send a key index, so the
  worst a stranger on your LAN can do is press one of your own keys. Fine at
  home, think twice on a shared network.
- On the Guition, WiFi activity can make the RGB panel jitter. If it does,
  drop `freq_write` in `board.hpp` to 10-12MHz.
- It still needs power. A USB power bank or wall plug is the easy answer.

## Config

`morphpad.json` is JSON with `//` comments and trailing commas allowed.

| Field | Meaning |
|---|---|
| `port` | `auto`, a device path, `tcp:host:port`, or a comma separated list tried in order |
| `theme` | `dark` or `light` |
| `cols`, `rows` | keys per page, 2x2 by default. Up to 32 keys per layout, paged |
| `icons_dir` | folder of icon PNGs, `icons` next to the config by default |
| `dim_after` | seconds idle before the pad dims, 0 for never |
| `layouts` | folders: named layouts reached with `goto` or the menu |
| `default` | layout for any app without its own |
| `apps[].bundle` | bundle id, e.g. `com.apple.Terminal` (`osascript -e 'id of app "Terminal"'`) |
| `apps[].contexts[].title` | regex on the window title, first match wins, case insensitive |

Each key has a `label`, and optionally `sub` (small hint, top right), `icon`,
`tone` (`accent`, `warn`, `dim`) or `color` (`"#1F6FEB"`, any tile fill, text
flips to black or white to suit). Then `do`, which is one step or a list:

| Step | Example |
|---|---|
| `keys` | `"cmd+shift+["` |
| `type` | `"git status -sb\n"` (unicode, layout independent, `\n` is Return) |
| `shell` | `"open -a Terminal"` |
| `shortcut` | `"Start Focus"` |
| `applescript` | `"tell application \"Music\" to playpause"` |
| `wait` | `250` (ms) |

### Live keys

```jsonc
{ "label": "sound", "icon": "speaker-high",
  "do": { "applescript": "set volume output muted (not (output muted of (get volume settings)))" },
  "live": { "shell": "osascript -e 'output muted of (get volume settings)'", "every": 4, "states": [
    { "match": "true",  "label": "muted", "icon": "speaker-x", "tone": "warn" },
    { "match": "false", "label": "sound" } ] } }
```

| Field | Meaning |
|---|---|
| `shell` | command to poll, run with `/bin/sh` from the config's folder |
| `builtin` | `clock`, no process spawned |
| `every` | seconds between polls, default 5, minimum 0.5 |
| `into` | where one line of output goes: `sub` (default) or `label` |
| `states` | restyle rules, first `match` wins: `label`, `sub`, `icon`, `tone`, `color` |

One line of output fills `sub`. Two lines fill `label` and `sub`. Any further
lines are there for `states` to match on, which is how the scripts report
things like `playing` or `dirty` without showing them. After every key press
the visible live keys re-poll straight away, so toggles flip at once.

Things that bite:

- The pad's fonts are ASCII only. Accented track titles are folded (`é` to `e`),
  anything else is dropped, and each field is cut at 19 characters.
- Commands get 4 seconds, then they're killed and the tile shows its base text.
- `scripts/term-git.sh` and `scripts/media.sh` talk to Terminal, Spotify and
  Music through AppleScript. macOS asks for Automation permission the first time.
- Polling `osascript` every few seconds is cheap but not free. If you care,
  raise `every`.

### Folders and other steps

`layouts` holds layouts that aren't tied to an app. A key with
`"do": { "goto": "System" }` opens one, and `{ "goto": "auto" }` goes back to
following focus. They also show up in the menu.

`"open": "Calendar"` launches an app and `"url": "https://..."` opens a link.

The config is reloaded when you save it. A config that doesn't parse is logged
and ignored. `dim_after` dims the backlight after that many seconds without a
touch; the next touch only wakes it.

### Icons

`icons/` holds 115 icons from the Phosphor fill set (MIT, licence in the folder)
as 128px PNGs. To add one, drop any PNG with a transparent background in there
and use its file name without `.png`. The daemon scales each icon to the size
the pad asks for and sends it as a 1-bit mask, which the pad tints to match the
tile. So icons are single colour, and bold solid shapes read best. The pad
caches them, so a layout is only slow the first time it appears (under a second
over USB on the 4" screen).

Terminal contexts work because Terminal.app puts the active process name in the
window title. If yours doesn't, turn it on in Terminal > Settings > Profiles >
Window. Run the daemon with `-v` to see the exact titles it's matching against.

## Status

v0.4. The daemon, config, protocol, TCP transport, icons, live keys, folders,
hot reload and simulator are tested on
Linux with the focus watcher stubbed. The macOS cgo layer (`darwin.go`,
`serial_darwin.go`), the firmware and the macOS commands behind the shipped live
keys (`osascript`, `pmset`, `scripts/*.sh`) have not been run yet.

Next: launchd plist, more app layouts, swipe gestures, long-press actions,
BLE transport, a config editor.
