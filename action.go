package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

// macOS virtual key codes (ANSI positions).
var keyCodes = map[string]uint16{
	"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
	"b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
	"1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26,
	"-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35,
	"l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45,
	"m": 46, ".": 47, "`": 50,
	"return": 36, "enter": 36, "tab": 48, "space": 49, "backspace": 51, "delete": 51,
	"escape": 53, "esc": 53, "forwarddelete": 117,
	"home": 115, "end": 119, "pageup": 116, "pagedown": 121,
	"left": 123, "right": 124, "down": 125, "up": 126,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97, "f7": 98, "f8": 100,
	"f9": 101, "f10": 109, "f11": 103, "f12": 111,
}

const (
	flagShift = 1 << 17
	flagCtrl  = 1 << 18
	flagAlt   = 1 << 19
	flagCmd   = 1 << 20
)

// parseCombo turns "cmd+shift+k" into a key code and CGEvent modifier flags.
func parseCombo(s string) (code uint16, flags uint64, err error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	// "cmd++" style: a trailing empty part means the literal plus key (shift+=)
	have := false
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch p {
		case "cmd", "command":
			flags |= flagCmd
		case "ctrl", "control":
			flags |= flagCtrl
		case "alt", "opt", "option":
			flags |= flagAlt
		case "shift":
			flags |= flagShift
		default:
			c, ok := keyCodes[p]
			if !ok {
				return 0, 0, fmt.Errorf("unknown key %q in %q", p, s)
			}
			if have {
				return 0, 0, fmt.Errorf("more than one non-modifier key in %q", s)
			}
			code, have = c, true
		}
	}
	if !have {
		return 0, 0, fmt.Errorf("no key in %q", s)
	}
	return code, flags, nil
}

func (s Step) validate() error {
	n := 0
	for _, set := range []bool{s.Keys != "", s.Type != "", s.Shell != "", s.Shortcut != "", s.AppleScript != "", s.Wait > 0, s.Open != "", s.URL != "", s.Goto != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("each step needs exactly one of keys/type/shell/shortcut/applescript/wait/open/url/goto")
	}
	if s.Keys != "" {
		_, _, err := parseCombo(s.Keys)
		return err
	}
	return nil
}

// Runner executes macros one at a time so two quick taps never interleave.
type Runner struct {
	q      chan job
	dryRun bool
	dir    string       // working directory for shell steps, so scripts/ resolves
	Goto   func(string) // layout switch, handled by the daemon rather than the OS
}

type job struct {
	steps Steps
	done  func()
}

func NewRunner(dry bool) *Runner {
	r := &Runner{q: make(chan job, 16), dryRun: dry}
	go func() {
		for j := range r.q {
			for _, s := range j.steps {
				r.step(s)
			}
			if j.done != nil {
				j.done()
			}
		}
	}()
	return r
}

func (r *Runner) Run(s Steps, done func()) {
	select {
	case r.q <- job{s, done}:
	default:
		log.Printf("action queue full, dropped a press")
	}
}

func (r *Runner) step(s Step) {
	if s.Goto != "" {
		if r.Goto != nil {
			r.Goto(s.Goto)
		}
		return
	}
	if r.dryRun {
		log.Printf("dry-run: %+v", s)
		return
	}
	switch {
	case s.Keys != "":
		code, flags, _ := parseCombo(s.Keys)
		postKey(code, flags)
		time.Sleep(15 * time.Millisecond)
	case s.Type != "":
		typeText(s.Type)
	case s.Shell != "":
		c := exec.Command(userShell(), "-lc", s.Shell)
		c.Dir = r.dir
		run(c)
	case s.Open != "":
		run(exec.Command("open", "-a", s.Open))
	case s.URL != "":
		run(exec.Command("open", s.URL))
	case s.Shortcut != "":
		run(exec.Command("shortcuts", "run", s.Shortcut))
	case s.AppleScript != "":
		run(exec.Command("osascript", "-e", s.AppleScript))
	case s.Wait > 0:
		time.Sleep(time.Duration(s.Wait) * time.Millisecond)
	}
}

func run(c *exec.Cmd) {
	if out, err := c.CombinedOutput(); err != nil {
		log.Printf("%s failed: %v: %s", c.Path, err, strings.TrimSpace(string(out)))
	}
}

// userShell is zsh on a Mac. The fallback only matters off macOS.
func userShell() string {
	if _, err := os.Stat("/bin/zsh"); err == nil {
		return "/bin/zsh"
	}
	return "/bin/sh"
}
