// morphpad: a context aware macro pad. The daemon watches the focused app and
// window title, pushes the matching layout to a touchscreen pad over serial,
// and runs the macro when a key is pressed.
package main

import (
	"flag"
	"log"
	"os"
	"sync"
	"time"
)

type Focus struct{ Bundle, Title string }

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

	var (
		mu  sync.Mutex
		cur = cfg.Resolve("", "")
		id  = 1
	)
	runner := NewRunner(*dry)
	link := &Link{port: cfg.Port}
	push := func() {
		mu.Lock()
		b := encodeLayout(cfg, cur, id)
		mu.Unlock()
		link.Send(b)
	}
	link.OnConnect = push
	link.OnMsg = func(m padMsg) {
		switch m.T {
		case "hello":
			log.Printf("pad: %dx%d fw %s", m.W, m.H, m.FW)
			push()
		case "wifi":
			log.Printf("pad: wifi %s %s", m.State, m.IP)
		case "press":
			mu.Lock()
			var k *Key
			// A press that raced a layout change belongs to the old layout: drop it.
			if m.ID == id && m.I >= 0 && m.I < len(cur.Keys) {
				k = cur.Keys[m.I]
			}
			name := cur.Name
			mu.Unlock()
			if k != nil {
				log.Printf("press: %s > %s", name, k.Label)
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
		mu.Lock()
		changed := r.Sig != cur.Sig
		if changed {
			cur = r
			id++
		}
		mu.Unlock()
		if changed {
			log.Printf("layout: %s", r.Name)
			push()
		}
	}
}
