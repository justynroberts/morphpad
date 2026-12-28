package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Learn mode builds a layout from what an app can actually do. Two sources:
// the shortcuts you press while it watches, and the app's own menu bar, which
// gives every shortcut a proper name ("File > New Tab") so keys label themselves.

type menuItem struct {
	Path  string // "File > New Tab"
	Title string // "New Tab"
	Combo string // "cmd+t"
}

// codeNames is keyCodes reversed, with one preferred name per key.
var codeNames = func() map[uint16]string {
	m := map[uint16]string{}
	names := make([]string, 0, len(keyCodes))
	for n := range keyCodes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if _, ok := m[keyCodes[n]]; !ok {
			m[keyCodes[n]] = n
		}
	}
	for _, n := range []string{"return", "escape", "backspace"} {
		m[keyCodes[n]] = n
	}
	return m
}()

func comboString(key string, ctrl, alt, cmd, shift bool) string {
	var p []string
	if ctrl {
		p = append(p, "ctrl")
	}
	if alt {
		p = append(p, "alt")
	}
	if cmd {
		p = append(p, "cmd")
	}
	if shift {
		p = append(p, "shift")
	}
	return strings.Join(append(p, key), "+")
}

// comboFromEvent names a captured key press. Plain typing is ignored: a combo
// needs cmd, ctrl or alt, or to be a function key.
func comboFromEvent(code uint16, flags uint64) (string, bool) {
	name, ok := codeNames[code]
	if !ok {
		return "", false
	}
	ctrl, alt, cmd, shift := flags&flagCtrl != 0, flags&flagAlt != 0, flags&flagCmd != 0, flags&flagShift != 0
	isFn := len(name) > 1 && name[0] == 'f' && name[1] >= '1' && name[1] <= '9'
	if !ctrl && !alt && !cmd && !isFn {
		return "", false
	}
	return comboString(name, ctrl, alt, cmd, shift), true
}

// parseMenus reads the tab separated dump the macOS layer produces:
// path, command character, virtual key (-1 if none), AX modifier bits.
func parseMenus(blob string) []menuItem {
	var out []menuItem
	seen := map[string]bool{}
	for _, line := range strings.Split(blob, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		path := strings.TrimSpace(f[0])
		top, _, _ := strings.Cut(path, " > ")
		if top == "Apple" || strings.Contains(path, "Services >") || path == "" {
			continue
		}
		key := ""
		if c := strings.ToLower(f[1]); c != "" {
			if _, ok := keyCodes[c]; ok {
				key = c
			}
		}
		if vk, err := strconv.Atoi(f[2]); key == "" && err == nil && vk >= 0 {
			key = codeNames[uint16(vk)]
		}
		if key == "" {
			continue
		}
		// AX modifier bits: 1 shift, 2 option, 4 control, 8 means "no command key".
		mods, _ := strconv.Atoi(f[3])
		combo := comboString(key, mods&4 != 0, mods&2 != 0, mods&8 == 0, mods&1 != 0)
		if seen[combo] {
			continue
		}
		seen[combo] = true
		title := path
		if i := strings.LastIndex(path, " > "); i >= 0 {
			title = path[i+3:]
		}
		out = append(out, menuItem{Path: path, Title: title, Combo: combo})
	}
	return out
}

var guesses = []struct {
	re      *regexp.Regexp
	icon    string
	tone    string
	confirm bool
}{
	{regexp.MustCompile(`(?i)\bquit\b`), "sign-out", "warn", true},
	{regexp.MustCompile(`(?i)\b(delete|remove|trash)\b`), "trash", "warn", true},
	{regexp.MustCompile(`(?i)\bclose\b`), "x-circle", "warn", false},
	{regexp.MustCompile(`(?i)\bsave\b`), "floppy-disk", "accent", false},
	{regexp.MustCompile(`(?i)\b(export|render|bounce)\b`), "export", "", false},
	{regexp.MustCompile(`(?i)\bnew\b`), "plus-square", "", false},
	{regexp.MustCompile(`(?i)\bopen\b`), "folder-open", "", false},
	{regexp.MustCompile(`(?i)\b(find|search)\b`), "magnifying-glass", "", false},
	{regexp.MustCompile(`(?i)\bundo\b`), "arrow-u-up-left", "", false},
	{regexp.MustCompile(`(?i)\bredo\b`), "arrow-u-up-right", "", false},
	{regexp.MustCompile(`(?i)\bcut\b`), "scissors", "", false},
	{regexp.MustCompile(`(?i)\b(copy|duplicate)\b`), "copy", "", false},
	{regexp.MustCompile(`(?i)\bpaste\b`), "clipboard", "", false},
	{regexp.MustCompile(`(?i)\bselect\b`), "selection-all", "", false},
	{regexp.MustCompile(`(?i)\b(record|capture)\b`), "record", "warn", false},
	{regexp.MustCompile(`(?i)\b(play|run|start|build)\b`), "play", "", false},
	{regexp.MustCompile(`(?i)\b(stop|cancel)\b`), "stop", "", false},
	{regexp.MustCompile(`(?i)\b(reload|refresh)\b`), "arrow-clockwise", "", false},
	{regexp.MustCompile(`(?i)\b(back|previous)\b`), "arrow-left", "", false},
	{regexp.MustCompile(`(?i)\b(forward|next)\b`), "arrow-right", "", false},
	{regexp.MustCompile(`(?i)\b(settings|preferences)\b`), "gear", "", false},
	{regexp.MustCompile(`(?i)\bhide\b`), "eye-slash", "", false},
	{regexp.MustCompile(`(?i)\b(show|view|toggle)\b`), "eye", "", false},
	{regexp.MustCompile(`(?i)\b(zoom|full ?screen)\b`), "corners-out", "", false},
	{regexp.MustCompile(`(?i)\bsplit\b`), "columns", "", false},
	{regexp.MustCompile(`(?i)\b(group|consolidate|merge)\b`), "arrows-merge", "", false},
	{regexp.MustCompile(`(?i)\b(loop|repeat)\b`), "repeat", "", false},
	{regexp.MustCompile(`(?i)\btab\b`), "tabs", "", false},
	{regexp.MustCompile(`(?i)\bwindow\b`), "app-window", "", false},
	{regexp.MustCompile(`(?i)\b(rename|edit)\b`), "pencil-simple", "", false},
	{regexp.MustCompile(`(?i)\b(debug|inspect)\b`), "bug", "", false},
	{regexp.MustCompile(`(?i)\bterminal\b`), "terminal-window", "", false},
	{regexp.MustCompile(`(?i)\b(info|about)\b`), "info", "", false},
}

// shortLabel trims a menu title to something that fits a tile.
func shortLabel(title string) string {
	t := strings.ToLower(strings.TrimRight(strings.TrimSpace(title), ".… "))
	out := ""
	for _, w := range strings.Fields(t) {
		if out != "" && len(out)+1+len(w) > 14 {
			break
		}
		if out != "" {
			out += " "
		}
		out += w
	}
	if len(out) > 14 {
		out = out[:14]
	}
	return out
}

// keyFor turns a named shortcut into a tile, guessing an icon from the name.
func keyFor(title, combo string) *Key {
	k := &Key{Label: shortLabel(title), Sub: combo, Icon: "command", Do: Steps{{Keys: combo}}}
	if k.Label == "" {
		k.Label = combo
	}
	for _, g := range guesses {
		if g.re.MatchString(title) {
			k.Icon, k.Tone, k.Confirm = g.icon, g.tone, g.confirm
			break
		}
	}
	return k
}

// A single step is written as an object, the way you'd write it by hand.
func (s Steps) MarshalJSON() ([]byte, error) {
	if len(s) == 1 {
		return json.Marshal(s[0])
	}
	return json.Marshal([]Step(s))
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(name string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		s = "app"
	}
	return s
}

// mergeLayoutFile adds keys to layouts/<app>.json, creating it if needed.
// Shortcuts the file already has are skipped. A file that learn mode rewrites
// loses its comments, which is the price of round-tripping JSON.
func mergeLayoutFile(path, bundle, name string, keys []*Key) (added int, err error) {
	var fl fileLayout
	if raw, rerr := os.ReadFile(path); rerr == nil {
		if err := strict(stripJSONC(raw), &fl); err != nil {
			return 0, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
	} else {
		fl.Bundle, fl.Name, fl.Icon = bundle, name, "app-window"
	}
	have := map[string]bool{}
	for _, k := range fl.Keys {
		if k != nil && len(k.Do) == 1 && k.Do[0].Keys != "" {
			have[k.Do[0].Keys] = true
		}
	}
	for _, k := range keys {
		if len(fl.Keys) >= maxKeys {
			break
		}
		if have[k.Do[0].Keys] {
			continue
		}
		have[k.Do[0].Keys] = true
		fl.Keys = append(fl.Keys, k)
		added++
	}
	b, err := json.MarshalIndent(fl, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	return added, os.WriteFile(path, append(b, '\n'), 0o644)
}

type learned struct {
	bundle, name string
	pid          int
	combos       []string
	count        map[string]int
}

func runLearn(args []string) {
	fs := flag.NewFlagSet("learn", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	menus := fs.Bool("menus", false, "skip the watching: take every shortcut from the app's menu bar")
	fs.Parse(args)
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	in := bufio.NewReader(os.Stdin)

	if *menus {
		fmt.Println("Switch to the app you want. Reading its menus in 4 seconds...")
		time.Sleep(4 * time.Second)
		pid, bundle, name, ok := frontApp()
		if !ok {
			fmt.Fprintln(os.Stderr, "Couldn't see the front app. Learn mode needs macOS and Accessibility permission.")
			os.Exit(1)
		}
		items := parseMenus(appMenus(pid))
		if len(items) == 0 {
			fmt.Fprintf(os.Stderr, "%s has no menu shortcuts I can read.\n", name)
			os.Exit(1)
		}
		var keys []*Key
		for _, it := range items {
			keys = append(keys, keyFor(it.Title, it.Combo))
		}
		file := filepath.Join(cfg.LayoutsDir, slug(name)+".json")
		n, err := mergeLayoutFile(file, bundle, name, keys)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s: found %d shortcuts, added %d to %s\n", name, len(items), n, file)
		if len(items) > n {
			fmt.Printf("A layout holds %d keys, so trim the file to the ones you want and run this again for more.\n", maxKeys)
		}
		return
	}

	if !learnStart() {
		fmt.Fprintln(os.Stderr, "Can't watch the keyboard. Learn mode needs macOS, and Input Monitoring permission for this terminal")
		fmt.Fprintln(os.Stderr, "(System Settings > Privacy & Security > Input Monitoring). Or try: morphpad learn -menus")
		os.Exit(1)
	}
	fmt.Println("Learning. Switch to your app and use the shortcuts you want on the pad.")
	fmt.Println("Come back here and press Return when you're done.")
	apps := map[string]*learned{}
	var order []string
	done := make(chan struct{})
	go func() { in.ReadString('\n'); close(done) }()
loop:
	for {
		select {
		case <-done:
			break loop
		case <-time.After(40 * time.Millisecond):
		}
		for {
			code, flags, ok := learnNext()
			if !ok {
				break
			}
			combo, ok := comboFromEvent(code, flags)
			if !ok {
				continue
			}
			pid, bundle, name, ok := frontApp()
			if !ok || bundle == "" {
				continue
			}
			a := apps[bundle]
			if a == nil {
				a = &learned{bundle: bundle, name: name, pid: pid, count: map[string]int{}}
				apps[bundle] = a
				order = append(order, bundle)
			}
			if a.count[combo] == 0 {
				a.combos = append(a.combos, combo)
				fmt.Printf("  %-16s %s\n", name, combo)
			}
			a.count[combo]++
		}
	}
	if len(order) == 0 {
		fmt.Println("Nothing captured.")
		return
	}
	for _, b := range order {
		a := apps[b]
		titles := map[string]string{}
		for _, it := range parseMenus(appMenus(a.pid)) {
			titles[it.Combo] = it.Title
		}
		fmt.Printf("\n%s: Return keeps the suggested label, or type your own, or - to skip.\n", a.name)
		var keys []*Key
		for _, combo := range a.combos {
			k := keyFor(titles[combo], combo)
			hint := titles[combo]
			if hint == "" {
				hint = "not in the menus"
			}
			fmt.Printf("  %-18s %-28s [%s] ", combo, hint, k.Label)
			line, _ := in.ReadString('\n')
			line = strings.TrimSpace(line)
			if line == "-" {
				continue
			}
			if line != "" {
				k.Label = line
			}
			keys = append(keys, k)
		}
		if len(keys) == 0 {
			continue
		}
		file := filepath.Join(cfg.LayoutsDir, slug(a.name)+".json")
		n, err := mergeLayoutFile(file, a.bundle, a.name, keys)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		fmt.Printf("  added %d keys to %s\n", n, file)
	}
	fmt.Println("\nIf the daemon is running, the pad has them already.")
}
