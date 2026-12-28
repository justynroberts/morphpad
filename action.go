package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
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

// kind names the step's action, and is how validate checks there is exactly one.
func (s Step) kinds() []string {
	var k []string
	add := func(set bool, name string) {
		if set {
			k = append(k, name)
		}
	}
	add(s.Keys != "", "keys")
	add(s.Type != "", "type")
	add(s.Shell != "", "shell")
	add(s.Shortcut != "", "shortcut")
	add(s.AppleScript != "", "applescript")
	add(s.Wait > 0, "wait")
	add(s.Open != "", "open")
	add(s.URL != "", "url")
	add(s.Goto != "", "goto")
	add(s.Copy != "", "copy")
	add(s.Paste != "", "paste")
	add(s.Notify != "", "notify")
	add(s.Stop != "", "stop")
	add(s.AI != "", "ai")
	add(s.Ask != "", "ask")
	add(s.If != "", "if")
	add(s.Repeat > 0, "repeat")
	add(s.WaitFor != nil, "wait_for")
	return k
}

func (s Step) kind() string {
	if k := s.kinds(); len(k) == 1 {
		return k[0]
	}
	return "?"
}

var varName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*$`)

func (s Step) validate() error {
	k := s.kinds()
	if len(k) != 1 {
		return fmt.Errorf("each step needs exactly one action (keys, type, shell, applescript, shortcut, open, url, wait, wait_for, goto, copy, paste, notify, ai, ask, if, repeat, stop), found %d", len(k))
	}
	kind := k[0]
	if s.Keys != "" && !strings.Contains(s.Keys, "{{") {
		if _, _, err := parseCombo(s.Keys); err != nil {
			return err
		}
	}
	if s.As != "" && !varName.MatchString(s.As) {
		return fmt.Errorf("as %q should be a plain name", s.As)
	}
	if kind != "ai" && (s.With != "" || s.Model != "" || s.System != "") {
		return fmt.Errorf("with, model and system only go on an ai step")
	}
	if kind == "ask" && (len(s.Choices) < 1 || len(s.Choices) > 15) {
		return fmt.Errorf("ask needs between 1 and 15 choices")
	}
	if kind != "ask" && len(s.Choices) > 0 {
		return fmt.Errorf("choices only go on an ask step")
	}
	if kind != "if" && (s.Matches != "" || len(s.Then) > 0 || len(s.Else) > 0) {
		return fmt.Errorf("matches, then and else only go on an if step")
	}
	if kind == "if" {
		if _, err := ciRegex(s.Matches); err != nil {
			return err
		}
	}
	if kind == "repeat" && (len(s.Steps) == 0 || s.Repeat > 1000) {
		return fmt.Errorf("repeat needs steps, and at most 1000 rounds")
	}
	if kind != "repeat" && len(s.Steps) > 0 {
		return fmt.Errorf("steps only go on a repeat step")
	}
	if s.WaitFor != nil {
		if s.WaitFor.App == "" && s.WaitFor.Title == "" {
			return fmt.Errorf("wait_for needs an app or a title")
		}
		for _, p := range []string{s.WaitFor.App, s.WaitFor.Title} {
			if _, err := ciRegex(p); err != nil {
				return err
			}
		}
	}
	for _, nested := range []Steps{s.Then, s.Else, s.Steps} {
		for _, n := range nested {
			if err := n.validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

// macroUI is how a running macro talks to the tile that started it.
type macroUI struct {
	progress func(text string) // show this in the tile's hint line
	done     func(err error, touched bool)
}

type job struct {
	steps Steps
	ui    macroUI
	tag   string            // which tile (or trigger) started it, for cancelling
	vars  map[string]string // variables the macro starts with
}

// Runner executes macros one at a time so two quick taps never interleave.
// Everything that touches the pad or the daemon's state comes in as a hook.
type Runner struct {
	q      chan job
	dryRun bool
	dir    string // working directory for shell steps, so scripts/ resolves

	mu        sync.Mutex
	curTag    string
	curCancel context.CancelFunc
	curStart  time.Time

	Goto  func(string)                                                             // switch layout
	Ask   func(ctx context.Context, title string, choices []string) (string, bool) // question on the pad
	Focus func() Focus                                                             // what's in front right now
	Live  func(name string) string                                                 // a pushed or polled value
	AI    func() AIConfig
}

func NewRunner(dry bool) *Runner {
	r := &Runner{q: make(chan job, 16), dryRun: dry}
	go func() {
		for j := range r.q {
			r.runJob(j)
		}
	}()
	return r
}

// CancelIfRunning stops the macro a tile started, if it has been going for at
// least minAge. Tapping a busy tile again is how you cancel from the pad; the
// age check keeps fast repeat-press keys (volume, undo) from cancelling
// themselves instead of queueing.
func (r *Runner) CancelIfRunning(tag string, minAge time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.curCancel == nil || r.curTag != tag || time.Since(r.curStart) < minAge {
		return false
	}
	r.curCancel()
	return true
}

func (r *Runner) Run(s Steps, ui macroUI, tag string) { r.RunWith(s, ui, tag, nil) }

// RunWith starts a macro with some variables already set. Value triggers use
// it to hand over the value that set them off as {{value}}.
func (r *Runner) RunWith(s Steps, ui macroUI, tag string, vars map[string]string) {
	select {
	case r.q <- job{s, ui, tag, vars}:
	default:
		log.Printf("action queue full, dropped a press")
	}
}

// userShell is zsh on a Mac. The fallback only matters off macOS.
func userShell() string {
	if _, err := os.Stat("/bin/zsh"); err == nil {
		return "/bin/zsh"
	}
	return "/bin/sh"
}
