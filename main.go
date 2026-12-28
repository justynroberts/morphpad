// morphpad: a context aware macro pad. The daemon watches the focused app and
// window title, pushes the matching layout to a touchscreen pad, keeps live
// tiles up to date, and runs the macro when a key is pressed.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Focus struct{ Bundle, Title, URL string }

// state decides what the pad shows: the menu if it's open, else a pinned
// layout (picked from the menu or reached with a goto step), else whatever
// the focus calls for.
type state struct {
	mu        sync.Mutex
	cfg       *Config
	all       []Resolved
	lastFocus Focus
	focus     Resolved
	pinned    *Resolved
	menu      bool
	id        int

	learn *learnSession // non-nil while the pad is in learn mode

	armed   int // key waiting for its confirming second tap, -1 if none
	armedID int
	armedAt time.Time

	live     *liveEngine
	icons    *iconStore
	iconSize int
	sent     map[string]bool // icons the pad already holds
}

func (s *state) menuLayout() Resolved {
	auto := &Key{Label: "auto", Sub: "follow focus", Icon: "crosshair"}
	if s.pinned == nil {
		auto.Tone = "accent"
	}
	keys := []*Key{auto, {Label: "learn", Sub: "teach new keys", Icon: "magic-wand", Color: "#8250DF"}}
	for _, r := range s.all {
		if len(keys) == maxKeys {
			break
		}
		label, sub, found := strings.Cut(r.Name, " / ")
		if !found {
			sub = "base"
		}
		k := &Key{Label: label, Sub: sub, Icon: r.Icon}
		if s.pinned != nil && s.pinned.Sig == r.Sig {
			k.Tone = "accent"
		}
		keys = append(keys, k)
	}
	return Resolved{Sig: "menu", Name: "Layouts", Keys: keys}
}

// current must be called with mu held.
func (s *state) current() (r Resolved, pin, menu bool) {
	switch {
	case s.learn != nil:
		return s.learn.layout(), false, false
	case s.menu:
		return s.menuLayout(), s.pinned != nil, true
	case s.pinned != nil:
		return *s.pinned, true, false
	}
	return s.focus, false, false
}

// iconMsgs works out which icons the pad still needs. mu must be held. With
// full set, an overflowing cache is cleared and refilled; without it the
// caller is told to fall back to a full push instead.
func (s *state) iconMsgs(keys []*Key, full bool) (out [][]byte, have map[string]bool, overflow bool) {
	have = map[string]bool{}
	var fresh []string
	for _, k := range keys {
		if k == nil || k.Icon == "" || have[k.Icon] {
			continue
		}
		if s.icons.message(k.Icon, s.iconSize) == nil {
			continue
		}
		have[k.Icon] = true
		if !s.sent[k.Icon] {
			fresh = append(fresh, k.Icon)
		}
	}
	if len(s.sent)+len(fresh) > padIconSlots {
		if !full {
			return nil, have, true
		}
		out = append(out, []byte(`{"t":"iconclear"}`))
		s.sent = map[string]bool{}
		fresh = fresh[:0]
		for n := range have {
			fresh = append(fresh, n)
		}
	}
	for _, n := range fresh {
		out = append(out, s.icons.message(n, s.iconSize))
		s.sent[n] = true
	}
	return out, have, false
}

func main() {
	if len(os.Args) > 1 {
		if cmd, ok := subcommands[os.Args[1]]; ok {
			cmd(os.Args[2:])
			return
		}
	}
	cfgPath := flag.String("config", "morphpad.json", "config file")
	port := flag.String("port", "", "override port: auto, /dev/cu.xxx, tcp:host:port, or a comma separated fallback list")
	dry := flag.Bool("dry-run", false, "log actions instead of running them")
	verbose := flag.Bool("v", false, "log every focus change")
	flag.Parse()
	log.SetFlags(log.Ltime)

	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if *port != "" {
		cfg.Port = *port
	}

	s := &state{cfg: cfg, all: cfg.All(), focus: cfg.Resolve("", "", ""), id: 1, armed: -1,
		live: newLiveEngine(cfg.dir), icons: newIconStore(cfg.Icons), iconSize: 48, sent: map[string]bool{}}
	runner := NewRunner(*dry)
	runner.dir = cfg.dir
	link := &Link{port: cfg.Port}

	var pushMu sync.Mutex // keeps one push's icons and layout together on the wire
	pushLocked := func() {
		s.mu.Lock()
		r, pin, menu := s.current()
		shown := Resolved{Name: r.Name, Keys: make([]*Key, len(r.Keys))}
		for i, k := range r.Keys {
			if k != nil {
				rk := renderKey(k, s.live)
				shown.Keys[i] = &rk
			}
		}
		out, have, _ := s.iconMsgs(shown.Keys, true)
		out = append(out, encodeLayout(s.cfg, shown, s.id, pin, menu, have))
		s.mu.Unlock()
		for _, b := range out {
			link.Send(b)
		}
	}
	push := func() {
		pushMu.Lock()
		defer pushMu.Unlock()
		pushLocked()
	}
	// pushLive restyles just the tiles fed by one live command.
	pushLive := func(id string) {
		pushMu.Lock()
		defer pushMu.Unlock()
		s.mu.Lock()
		r, _, menu := s.current()
		if menu {
			s.mu.Unlock()
			return
		}
		var keys []*Key
		var idx []int
		for i, k := range r.Keys {
			if k != nil && k.Live != nil && liveID(k.Live) == id {
				rk := renderKey(k, s.live)
				keys, idx = append(keys, &rk), append(idx, i)
			}
		}
		out, have, overflow := s.iconMsgs(keys, false)
		for n, k := range keys {
			out = append(out, encodeKey(k, s.id, idx[n], have))
		}
		s.mu.Unlock()
		if overflow {
			pushLocked()
			return
		}
		for _, b := range out {
			link.Send(b)
		}
	}
	s.live.onChange = pushLive
	// sendKey redraws one tile with whatever it's given, if that layout is still up.
	sendKey := func(id, i int, k *Key) {
		pushMu.Lock()
		defer pushMu.Unlock()
		s.mu.Lock()
		if s.id != id {
			s.mu.Unlock()
			return
		}
		out, have, _ := s.iconMsgs([]*Key{k}, false)
		out = append(out, encodeKey(k, id, i, have))
		s.mu.Unlock()
		for _, b := range out {
			link.Send(b)
		}
	}
	forget := func(size int) {
		s.mu.Lock()
		s.sent = map[string]bool{}
		if size > 0 {
			s.iconSize = size
		}
		s.mu.Unlock()
	}
	runner.Goto = func(name string) {
		s.mu.Lock()
		s.menu = false
		if strings.EqualFold(name, "auto") {
			s.pinned = nil
		} else {
			for _, r := range s.all {
				if strings.EqualFold(r.Name, name) {
					t := r
					s.pinned = &t
				}
			}
		}
		s.id++
		s.mu.Unlock()
		push()
	}

	lp := &padLearn{s: s, push: push, sendKey: sendKey}
	link.OnConnect = func() { forget(0); push() }
	link.OnMsg = func(m padMsg) {
		switch m.T {
		case "hello":
			log.Printf("pad: %dx%d fw %s", m.W, m.H, m.FW)
			forget(m.Ic) // a hello means the pad (re)booted with an empty icon cache
			push()
		case "wifi":
			log.Printf("pad: wifi %s %s", m.State, m.IP)
		case "menu":
			s.mu.Lock()
			if s.learn != nil { // the learning screen has its own way out
				s.mu.Unlock()
				return
			}
			s.menu = !s.menu
			s.id++
			s.mu.Unlock()
			push()
		case "press":
			s.mu.Lock()
			// A press that raced a layout change belongs to the old layout: drop it.
			if m.ID != s.id || m.I < 0 {
				s.mu.Unlock()
				return
			}
			if s.learn != nil {
				s.mu.Unlock()
				lp.press(m.I)
				return
			}
			if s.menu && m.I == 1 {
				s.mu.Unlock()
				lp.start()
				return
			}
			if s.menu {
				switch {
				case m.I == 0:
					s.pinned = nil
					log.Printf("menu: back to auto")
				case m.I-2 < len(s.all):
					t := s.all[m.I-2]
					s.pinned = &t
					log.Printf("menu: pinned %s", t.Name)
				}
				s.menu = false
				s.id++
				s.mu.Unlock()
				push()
				return
			}
			r, _, _ := s.current()
			var k *Key
			if m.I < len(r.Keys) {
				k = r.Keys[m.I]
			}
			if k == nil {
				s.mu.Unlock()
				return
			}
			steps, how := k.Do, "press"
			if m.Hold && len(k.Hold) > 0 {
				steps, how = k.Hold, "hold"
			}
			id, i := s.id, m.I
			if k.Confirm {
				if !(s.armed == i && s.armedID == id && time.Since(s.armedAt) < 3*time.Second) {
					// First tap: the tile asks, and forgets after three seconds.
					s.armed, s.armedID, s.armedAt = i, id, time.Now()
					s.mu.Unlock()
					sure := *k
					sure.Label, sure.Sub, sure.Tone, sure.Color = "sure?", "tap again", "warn", ""
					sendKey(id, i, &sure)
					time.AfterFunc(3*time.Second, func() {
						s.mu.Lock()
						still := s.armed == i && s.armedID == id
						if still {
							s.armed = -1
						}
						s.mu.Unlock()
						if still {
							rk := renderKey(k, s.live)
							sendKey(id, i, &rk)
						}
					})
					return
				}
				s.armed = -1
			}
			s.mu.Unlock()
			if k.Confirm {
				rk := renderKey(k, s.live)
				sendKey(id, i, &rk)
			}
			{
				log.Printf("%s: %s > %s", how, r.Name, k.Label)
				runner.Run(steps, func() {
					// Give the OS a beat to settle, then refresh the live tiles.
					time.Sleep(150 * time.Millisecond)
					s.live.kick()
				})
			}
		}
	}
	go link.Run()
	go func() {
		for range time.Tick(3 * time.Second) {
			link.Ping()
		}
	}()
	go func() {
		for range time.Tick(250 * time.Millisecond) {
			s.mu.Lock()
			r, _, menu := s.current()
			s.mu.Unlock()
			if !menu {
				s.live.tick(r.Keys)
			}
		}
	}()
	go serveAPI(s, runner, func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cfg.API
	}())
	go watchConfig(*cfgPath, func(c *Config) {
		s.mu.Lock()
		c.Port = s.cfg.Port // the link is already up; a port change needs a restart
		s.cfg, s.all = c, c.All()
		s.focus = c.Resolve(s.lastFocus.Bundle, s.lastFocus.Title, s.lastFocus.URL)
		if s.pinned != nil {
			name := s.pinned.Name
			s.pinned = nil
			for _, r := range s.all {
				if r.Name == name {
					t := r
					s.pinned = &t
				}
			}
		}
		s.id++
		s.mu.Unlock()
		log.Printf("config reloaded")
		push()
	})

	focus := make(chan Focus, 8)
	go watchFocus(time.Duration(cfg.PollMs)*time.Millisecond, focus)
	for f := range focus {
		s.mu.Lock()
		wantURL := s.cfg.usesURL && f.URL == ""
		s.mu.Unlock()
		if wantURL {
			// Only asked when a layout matches on URL, and only on a focus or title
			// change, so this is one AppleScript call per tab switch or navigation.
			f.URL = browserURL(f.Bundle)
		}
		s.mu.Lock()
		r := s.cfg.Resolve(f.Bundle, f.Title, f.URL)
		changed := r.Sig != s.focus.Sig
		s.lastFocus, s.focus = f, r
		// The pad only redraws if it's actually following focus right now.
		visible := changed && !s.menu && s.pinned == nil && s.learn == nil
		if visible {
			s.id++
		}
		s.mu.Unlock()
		if *verbose {
			log.Printf("focus: %s %q %s -> %s", f.Bundle, f.Title, f.URL, r.Name)
		}
		if visible {
			log.Printf("layout: %s", r.Name)
			push()
		}
	}
}

// watchConfig reloads the config when the file changes. A config that fails
// to parse is reported and ignored, so a typo never takes the pad down.
func watchConfig(path string, apply func(*Config)) {
	// The stamp covers the main file and everything in the layouts folder, so
	// adding, editing or deleting a layout file all count as a change.
	stamp := func() string {
		var b strings.Builder
		add := func(p string) {
			if st, err := os.Stat(p); err == nil {
				fmt.Fprintf(&b, "%s:%d:%d;", p, st.ModTime().UnixNano(), st.Size())
			}
		}
		add(path)
		dir := filepath.Join(filepath.Dir(path), "layouts")
		if c, err := LoadConfig(path); err == nil {
			dir = c.LayoutsDir
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, f := range files {
			add(f)
		}
		return b.String()
	}
	last := stamp()
	for range time.Tick(time.Second) {
		now := stamp()
		if now == last {
			continue
		}
		last = now
		c, err := LoadConfig(path)
		if err != nil {
			log.Printf("config not reloaded: %v", err)
			continue
		}
		apply(c)
	}
}
