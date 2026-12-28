# morphpad

A context aware macro pad for the Mac. A small Go daemon watches which app and
window you're in, pushes the matching key layout to a CYD touchscreen over USB
serial, and runs the macro when you tap a key.

The screen is four big icon tiles per page, with back, menu and forward buttons
underneath. Layouts with more than four keys spill onto further pages. The menu
button lists every layout so you can pin one and stop it following focus; pick
`auto` in the menu to go back.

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

### Icons

`icons/` holds 81 icons from the Phosphor fill set (MIT, licence in the folder)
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

v0.3. The daemon, config, protocol, TCP transport, icons and simulator are tested on
Linux with the focus watcher stubbed. The macOS cgo layer (`darwin.go`,
`serial_darwin.go`) and the firmware, WiFi included, have not been compiled or
run yet.

Next: config hot reload, launchd plist, idle dimming for battery use, swipe
gestures, BLE transport, a config editor.
