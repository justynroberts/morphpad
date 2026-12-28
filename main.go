// morphpad: a context aware macro pad. The daemon watches the focused app and
// window title, pushes the matching layout to a touchscreen pad, and runs the
// macro when a key is pressed.
package main

import (
	"flag"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

type Focus struct{ Bundle, Title string }

// state decides what the pad shows: the menu if it's open, else a pinned
// layout if one was picked from the menu, else whatever the focus calls for.
type state struct {
	mu     sync.Mutex
	cfg    *Config
	all    []Resolved
	focus  Resolved
	pinned *Resolved
	menu   bool
	id     int

	icons    *iconStore
	iconSize int
	sent     map[string]bool // icons the pad already holds
}

func (s *state) menuLayout() Resolved {
	auto := &Key{Label: "auto", Sub: "follow focus", Icon: "crosshair"}
	if s.pinned == nil {
		auto.Tone = "accent"
	}
	keys := []*Key{auto}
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
	case s.menu:
		return s.menuLayout(), s.pinned != nil, true
	case s.pinned != nil:
		return *s.pinned, true, false
	}
	return s.focus, false, false
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sim" {
		runSim(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "wifi" {
		runWifi(os.Args[2:])
		return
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

	s := &state{cfg: cfg, all: cfg.All(), focus: cfg.Resolve("", ""), id: 1,
		icons: newIconStore(cfg.Icons), iconSize: 48, sent: map[string]bool{}}
	runner := NewRunner(*dry)
	link := &Link{port: cfg.Port}
	var pushMu sync.Mutex // keeps one push's icons and layout together on the wire
	push := func() {
		pushMu.Lock()
		defer pushMu.Unlock()
		s.mu.Lock()
		r, pin, menu := s.current()
		have := map[string]bool{}
		var fresh []string
		for _, k := range r.Keys {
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
		var out [][]byte
		// The pad's icon cache is small. When it would overflow, start it over.
		if len(s.sent)+len(fresh) > padIconSlots {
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
		out = append(out, encodeLayout(cfg, r, s.id, pin, menu, have))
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
			if s.menu {
				switch {
				case m.I == 0:
					s.pinned = nil
					log.Printf("menu: back to auto")
				case m.I-1 < len(s.all):
					t := s.all[m.I-1]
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
			s.mu.Unlock()
			if k != nil {
				log.Printf("press: %s > %s", r.Name, k.Label)
				runner.Run(k.Do)
			}
		}
	}
	go link.Run()
	go func() {
		for range time.Tick(3 * time.Second) {
			link.Ping()
		}
	}()

	focus := make(chan Focus, 8)
	go watchFocus(time.Duration(cfg.PollMs)*time.Millisecond, focus)
	for f := range focus {
		r := cfg.Resolve(f.Bundle, f.Title)
		if *verbose {
			log.Printf("focus: %s %q -> %s", f.Bundle, f.Title, r.Name)
		}
		s.mu.Lock()
		changed := r.Sig != s.focus.Sig
		s.focus = r
		// The pad only redraws if it's actually following focus right now.
		visible := changed && !s.menu && s.pinned == nil
		if visible {
			s.id++
		}
		s.mu.Unlock()
		if visible {
			log.Printf("layout: %s", r.Name)
			push()
		}
	}
}
