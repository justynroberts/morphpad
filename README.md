# morphpad

A context aware macro pad for the Mac. A small Go daemon watches which app and
window you're in, pushes the matching key layout to a CYD touchscreen over USB
serial, and runs the macro when you tap a key.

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
watch the layout change. Type a key number and Return in the sim tab to press it.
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
| `cols`, `rows` | grid size, 4x3 by default |
| `default` | layout for any app without its own |
| `apps[].bundle` | bundle id, e.g. `com.apple.Terminal` (`osascript -e 'id of app "Terminal"'`) |
| `apps[].contexts[].title` | regex on the window title, first match wins, case insensitive |

Each key has `label`, optional `sub` and `tone` (`accent`, `warn`, `dim`), and
`do`, which is one step or a list:

| Step | Example |
|---|---|
| `keys` | `"cmd+shift+["` |
| `type` | `"git status -sb\n"` (unicode, layout independent, `\n` is Return) |
| `shell` | `"open -a Terminal"` |
| `shortcut` | `"Start Focus"` |
| `applescript` | `"tell application \"Music\" to playpause"` |
| `wait` | `250` (ms) |

Terminal contexts work because Terminal.app puts the active process name in the
window title. If yours doesn't, turn it on in Terminal > Settings > Profiles >
Window. Run the daemon with `-v` to see the exact titles it's matching against.

## Status

v0.2. The daemon, config, protocol, TCP transport and simulator are tested on
Linux with the focus watcher stubbed. The macOS cgo layer (`darwin.go`,
`serial_darwin.go`) and the firmware, WiFi included, have not been compiled or
run yet.

Next: config hot reload, launchd plist, idle dimming for battery use, swipe
pages, icons, BLE transport, a config editor.
