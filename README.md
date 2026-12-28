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

## Customising

Each app gets its own small file in `layouts/`. The main `morphpad.json` only
holds settings and the default layout. Save any of them and the pad updates.

### The editor

While the daemon runs, open **http://127.0.0.1:7792** in a browser.

The layout is drawn the way the pad draws it, one screen per page, side by
side. Click a tile to edit its label, hint, icon, fill and what it does when
tapped or held. Drag tiles to reorder them, or across pages. Shortcuts are
recorded by pressing them. **New layout** can start from whichever app is in
front. Save, and the pad has it within a second.

- Every save goes through the same checks as a hand edit. A layout the daemon
  couldn't run is refused with the reason, and the file is left as it was.
- Saving rewrites the file, so comments in it are dropped.
- Simple steps edit as one line. `if`, `repeat` and `wait_for` steps, and a
  tile's `live` block, show as JSON or are kept as they are.
- The editor is only served on this machine, and only answers a browser page
  it served itself, so a web page elsewhere can't write macros into it.

The editor is a small React app in `editor/`. Its build is committed and
embedded in the binary; `make editor` rebuilds it if you change it.

### Learn mode

**From the pad:** tap menu, then **learn**. The pad switches to a learning
screen and the daemon starts watching. Use your app's shortcuts as normal: your
app keeps focus, and the status tile echoes each one with its menu name as you
press it. Then tap:

- **done** to file everything it saw into `layouts/<app>.json`. The pad drops
  back to following focus and your new keys are there a second later.
- **all menus** to also take every shortcut in the front app's menu bar.
- **cancel** to throw the session away.

Labels and icons are guessed from the menu names. Tidy them up in the file
afterwards. The daemon's log shows what was captured.

**From a terminal**, when you'd rather name each key as you go:

    ./morphpad learn

Switch to your app and use the shortcuts you want on the pad. Come back to the
terminal, press Return, and it lists what it saw. Each shortcut is looked up in
the app's own menu bar, so `cmd+shift+k` arrives already named "Clear Scrollback"
with an icon guessed from the name. Accept, rename or skip each one, and they're
written to `layouts/<app>.json`. Run it again any time to add more; shortcuts
already in the file are skipped.

    ./morphpad learn -menus

Skips the watching and takes every shortcut in the front app's menus. Good for
a first pass on an app you wrote yourself: trim the file down afterwards.

Things that bite:

- Watching the keyboard needs Input Monitoring permission, on top of
  Accessibility: for your terminal, or for the morphpad binary itself if it
  runs at login. Without it the pad's status tile says so, and "all menus"
  (which only needs Accessibility) still works.
- It records key combinations (anything with cmd, ctrl or alt, and function
  keys), never plain typing, and nothing leaves the machine.
- When learn mode adds to an existing layout file it rewrites it, and comments
  in that file are lost.
- Electron and web apps often have thin menus, so more shortcuts come back as
  "not in the menus". They still work, you just name them yourself.

### By hand

| Command | What it does |
|---|---|
| `morphpad new "My App"` | scaffold a layout for whatever app is in front after 4 seconds |
| `morphpad new -bundle com.me.app "My App"` | same, by bundle id |
| `morphpad new -url localhost:5173 "My Web App"` | a layout for a web app, in any browser |
| `morphpad watch` | print bundle id, window title and tab URL as you move around |
| `morphpad icons git` | search icon names |
| `morphpad check` | validate everything and list layouts, pages and live keys |
| `morphpad set NAME VALUE` | push a value to a tile from a script |
| `morphpad install` / `uninstall` | start the daemon at login (launchd) |

A layout file is an app (`bundle`, or `bundles` for several sharing one layout),
a web app or single window (`url` or `title` at the top level), or a folder
(none of those). Contexts match on `title`, `url`, or both.

`"use": ["Prompts"]` on a layout appends a folder's keys to it. The shipped
Claude and ChatGPT layouts do this to share one set of prompt tiles, so you
edit `layouts/prompts.json` once. A file with both a `bundle` and a `url`
covers the desktop app and the site in one go.

Per key, on top of `do`:

- `"hold": { ... }` runs on a long press. The tile gets a corner notch.
- `"confirm": true` turns the tile into "sure?" and waits three seconds for a
  second tap. Use it on anything destructive.

### Tiles your own apps drive

A key with `"live": { "push": "build-status" }` shows whatever was last pushed
under that name, with the same one-line, two-line and `states` rules as any
live key:

    morphpad set build-status failing "3 tests"
    curl -d passing http://127.0.0.1:7792/set/build-status

So a test runner, a deploy script or an app you're building can light up its
own tile. The API listens on localhost only by default. Bind it wider with `"api"`
and callers have to send the pairing token as `X-Morphpad-Token`; the editor is
never served off-machine. It can set display values, switch
layout (`POST /goto/<name>`) and report state (`GET /state`); it can't run
macros. Set `"api": "off"` to disable it.

## Macros

A key's `do` (and `hold`) is a macro: a list of steps run in order on the Mac.
Beyond the simple steps in the table further down, a macro can hold values,
branch, loop, ask you something on the pad, wait for a window and call a model.

```jsonc
{ "label": "reply", "icon": "chat-text", "do": [
    { "if": "{{selection}}", "else": [ { "notify": "Select the message first" }, { "stop": "nothing selected" } ] },
    { "ask": "Reply how?", "choices": ["friendly", "brief", "firm"], "as": "tone" },
    { "ai": "Draft a reply to the message below. Tone: {{tone}}.\n\n{{selection}}", "as": "reply" },
    { "copy": "{{reply}}" },
    { "notify": "Reply is on the clipboard" } ] }
```

| Step | What it does |
|---|---|
| `"as": "name"` on a step | stores that step's output as `{{name}}`. Works on `shell`, `applescript`, `ai`, `ask` |
| `if` / `matches` / `then` / `else` | branch on a value. With `matches` it's a regex; without, anything non-empty that isn't false/0/no/off counts |
| `repeat` / `steps` | run the nested steps N times |
| `ask` / `choices` | pause and show the choices as tiles on the pad, plus cancel. Times out after a minute |
| `wait_for` | `{ "app": "com.apple.finder", "title": "Downloads", "timeout": 5000 }`: carry on when that window is in front |
| `ai` | send a prompt to a model. Options: `with` (provider), `system`, `model` |
| `copy` / `paste` | set the clipboard, or paste text into the front app and put the clipboard back |
| `notify` | macOS notification |
| `stop` | end the macro here |
| `"ignore_error": true` | carry on if this step fails. Otherwise a failed step ends the macro |

Variables, usable in any text field:

| Variable | Value |
|---|---|
| `{{selection}}`, `{{clipboard}}` | selected text in the front app, clipboard text |
| `{{app}}`, `{{bundle}}`, `{{title}}`, `{{url}}` | front app, its window title, browser tab URL |
| `{{date}}`, `{{time}}` | today, now |
| `{{last}}` | output of the last step that produced any |
| `{{live.name}}` | a value pushed with `morphpad set name ...` |
| `{{env.NAME}}`, `{{secret.NAME}}` | environment variable, Keychain secret |
| `{{anything}}` | whatever a step stored with `"as": "anything"` |

While a macro runs, its tile shows where it is (`2/5 thinking`). If a step
fails the tile says "failed" for three seconds and the reason is in the log.
Macros run one at a time, in the order you pressed them.

**Cancelling:** tap the tile again while its macro is running (it shows
progress in its hint line) and the macro stops, including a shell command or a
model call in flight. A second tap inside the first second queues another run
instead, so repeat-press keys like volume still work.

**Triggers** run a macro without a tap. They live in `morphpad.json`:

| `on` | Fires |
|---|---|
| `every` | every `every` seconds |
| `layout` | when focus brings the layout called `name` up |
| `value` | when the pushed value `name` starts matching `matches`. The value is `{{value}}` |
| `unlock` | when the Mac is unlocked or the display wakes |
| `start` | when the daemon starts |

**AI providers** live in the `ai` block of `morphpad.json`. A provider is a
command that takes the prompt (`claude -p` is built in, and it uses whatever
login the CLI already has) or an OpenAI-compatible chat endpoint, which covers
OpenAI itself and a local Ollama. Endpoint providers need a `model` set.

**Secrets** stay out of the config:

    ./morphpad secret set OPENAI_API_KEY

stores the value in the macOS Keychain, and `{{secret.OPENAI_API_KEY}}` reads it.

Things that bite:

- In `shell` steps a variable is passed as a quoted environment reference, so
  write `git commit -m {{msg}}` with no quotes of your own. Selected text can't
  break out into the command line that way.
- `{{selection}}` works by sending cmd+c and reading the clipboard, then putting
  the old clipboard back. Only plain text survives: an image on the clipboard is
  lost. Same for `paste`.
- Keystroke steps go to whatever has focus when they fire. Use `wait_for`
  rather than a fixed `wait` when a macro crosses apps.
- An `ai` step sends your selection or clipboard to that provider. Don't point
  it at text you wouldn't paste into the model yourself.
- A model's answer that gets pasted or run is unreviewed. The shipped AI commit
  key shows the message and asks on the pad before committing for that reason.

## Shipped layouts

| File | Follows |
|---|---|
| `terminal.json` | Terminal, with vim and ssh contexts, a live git tile and an AI commit key |
| `claude-code.json` | Claude Code in a terminal: stop, mode, approve, common asks |
| `claude.json` | Claude desktop app and claude.ai, plus the shared prompts |
| `chatgpt.json` | ChatGPT desktop app and chatgpt.com, plus the shared prompts |
| `prompts.json` | the shared prompt tiles: tap sends, hold types without sending |
| `ai-tools.json` | the AI folder: fix, shorten, reply, explain, summarise the selection in any app |
| `ableton-live.json` | Ableton Live transport, tracks, editing, views |
| `system.json` | the System folder of live stats and toggles |

Treat the app shortcuts in these as a starting point. Apps move their
shortcuts around between versions; learn mode reads the real ones.

## Lock, sleep and the screen

When the Mac locks or its display sleeps, the pad's screen goes off and presses
are ignored until you're back. `brightness` (10 to 255) and `dim_after` set the
backlight. `"swipe": true` lets you swipe across the tiles to change page; the
cost is that keys then fire when you lift your finger instead of on touch-down.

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

Provisioning also pairs the pad: a random token is stored in your Keychain and
handed to the pad over the cable. From then on, over WiFi, each side has to
prove it holds the token before the other will listen, without the token
crossing the network. A stranger on the LAN can no longer drive the pad or pose
as it. This is authentication, not encryption: tile labels still travel in the
clear. A pad flashed before v0.8 needs `morphpad wifi` run again.

Things that bite:

- 2.4GHz only, and the Mac and pad have to see each other. Guest networks,
  client isolation and some VPNs block that.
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
| `layouts_dir` | one file per app or folder, `layouts` next to the config by default |
| `api` | address of the local API, `127.0.0.1:7792` by default, `off` to disable |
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
| `push` | no polling: the value is set through the local API |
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

A layout file with no `bundle`, `url` or `title` is a folder. A key with
`"do": { "goto": "System" }` opens one, and `{ "goto": "auto" }` goes back to
following focus. They also show up in the menu.

`"open": "Calendar"` launches an app and `"url": "https://..."` opens a link.

The config is reloaded when you save it. A config that doesn't parse is logged
and ignored. `dim_after` dims the backlight after that many seconds without a
touch; the next touch only wakes it.

### Icons

`icons/` holds 173 icons from the Phosphor fill set (MIT, licence in the folder)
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

v0.8. The editor is tested (component tests, an axe pass, and by hand in a
browser against a running daemon). The macro engine (variables, branching, loops, capture, pad questions,
progress, AI providers) is tested with fakes for the keyboard and clipboard. The daemon, config, protocol, TCP transport, icons, live keys, folders,
hot reload, push API, hold, confirm, the layout tooling and simulator are tested on
Linux with the focus watcher stubbed. The macOS cgo layer (`darwin.go`,
`serial_darwin.go`), the firmware and the macOS commands behind the shipped live
keys (`osascript`, `pmset`, `scripts/*.sh`) have not been run yet. Learn mode's
logic (naming, menu parsing, file merging) is tested; its macOS half, the
keyboard watcher and menu bar reader in `learn_darwin.go`, has not been compiled.

Next: live Ableton state (tempo, transport, track), editing live values and
contexts in the editor, a case, BLE transport.
