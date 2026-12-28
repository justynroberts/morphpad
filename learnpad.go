package main

import (
	"fmt"
	"log"
	"path/filepath"
	"time"
)

// Learn mode from the pad. The Learn tile lives in the menu. While it's on,
// the pad shows four tiles (done, all menus, cancel, and a status tile that
// echoes each shortcut as you press it) and the daemon files what it saw into
// layouts/<app>.json when you tap done. No terminal involved, and since the
// pad isn't a Mac window, your app keeps focus the whole time.

type learnSession struct {
	apps   map[string]*learned
	order  []string
	titles map[string]map[string]string // bundle -> combo -> menu title
	n      int
	last   string // last combo seen
	lastBy string // bundle it was pressed in
	tapOK  bool
}

const (
	learnDone = iota
	learnMenus
	learnCancel
	learnStatus
)

func (ls *learnSession) layout() Resolved {
	done := &Key{Label: "done", Sub: "nothing yet", Icon: "check-circle", Tone: "dim"}
	if ls.n > 0 {
		done.Sub, done.Tone = fmt.Sprintf("save %d keys", ls.n), "accent"
	}
	status := &Key{Label: "listening", Sub: "use your shortcuts", Icon: "record", Tone: "warn"}
	switch {
	case !ls.tapOK:
		status = &Key{Label: "no keyboard", Sub: "Input Monitoring", Icon: "warning", Tone: "dim"}
	case ls.last != "":
		status.Label, status.Sub = ls.last, "not in the menus"
		if t := ls.titles[ls.lastBy][ls.last]; t != "" {
			status.Label, status.Sub = shortLabel(t), ls.last
		}
	}
	return Resolved{Sig: "learn", Name: "Learning", Keys: []*Key{
		done,
		{Label: "all menus", Sub: "of the front app", Icon: "list-bullets"},
		{Label: "cancel", Sub: "discard", Icon: "x-circle", Tone: "dim"},
		status,
	}}
}

type padLearn struct {
	s       *state
	push    func()
	sendKey func(id, i int, k *Key)
	tapOK   bool
	tapped  bool
}

func (lp *padLearn) start() {
	if !lp.tapped {
		// The keyboard watcher needs Input Monitoring. Without it "all menus" still works.
		lp.tapOK, lp.tapped = learnStart(), true
		if !lp.tapOK {
			log.Printf("learn: can't watch the keyboard. Give morphpad (or the terminal it runs in) Input Monitoring permission, then restart it.")
			lp.tapped = false // try again next time, in case permission was granted since
		}
	}
	for { // drop anything pressed before learning began
		if _, _, ok := learnNext(); !ok {
			break
		}
	}
	sess := &learnSession{apps: map[string]*learned{}, titles: map[string]map[string]string{}, tapOK: lp.tapOK}
	lp.s.mu.Lock()
	lp.s.learn, lp.s.menu = sess, false
	lp.s.id++
	lp.s.mu.Unlock()
	log.Printf("learn: started")
	lp.push()
	go lp.loop(sess)
}

// refresh redraws the done and status tiles.
func (lp *padLearn) refresh(sess *learnSession) {
	lp.s.mu.Lock()
	if lp.s.learn != sess {
		lp.s.mu.Unlock()
		return
	}
	id, keys := lp.s.id, sess.layout().Keys
	lp.s.mu.Unlock()
	lp.sendKey(id, learnDone, keys[learnDone])
	lp.sendKey(id, learnStatus, keys[learnStatus])
}

func (lp *padLearn) loop(sess *learnSession) {
	for {
		time.Sleep(40 * time.Millisecond)
		lp.s.mu.Lock()
		active := lp.s.learn == sess
		lp.s.mu.Unlock()
		if !active {
			return
		}
		changed := false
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
			lp.s.mu.Lock()
			a := sess.apps[bundle]
			if a == nil {
				a = &learned{bundle: bundle, name: name, pid: pid, count: map[string]int{}}
				sess.apps[bundle] = a
				sess.order = append(sess.order, bundle)
				// Reading a menu bar takes a second or two, so do it once per app, off to the side.
				go func() {
					t := menuTitles(pid)
					lp.s.mu.Lock()
					sess.titles[bundle] = t
					lp.s.mu.Unlock()
					lp.refresh(sess)
				}()
			}
			if a.count[combo] == 0 {
				a.combos = append(a.combos, combo)
				sess.n++
			}
			a.count[combo]++
			sess.last, sess.lastBy = combo, bundle
			lp.s.mu.Unlock()
			log.Printf("learn: %s %s", name, combo)
			changed = true
		}
		if changed {
			lp.refresh(sess)
		}
	}
}

func menuTitles(pid int) map[string]string {
	t := map[string]string{}
	for _, it := range parseMenus(appMenus(pid)) {
		t[it.Combo] = it.Title
	}
	return t
}

// press handles a tile on the learning screen.
func (lp *padLearn) press(i int) {
	lp.s.mu.Lock()
	sess := lp.s.learn
	if sess == nil || i == learnStatus || i < 0 || i > learnStatus {
		lp.s.mu.Unlock()
		return
	}
	lp.s.learn = nil
	lp.s.id++
	dir := lp.s.cfg.LayoutsDir
	lp.s.mu.Unlock()
	defer lp.push()

	if i == learnCancel {
		log.Printf("learn: cancelled")
		return
	}
	save := func(bundle, name string, keys []*Key) {
		if len(keys) == 0 {
			return
		}
		file := filepath.Join(dir, slug(name)+".json")
		n, err := mergeLayoutFile(file, bundle, name, keys)
		if err != nil {
			log.Printf("learn: %v", err)
			return
		}
		log.Printf("learn: added %d keys to %s", n, file)
	}
	for _, b := range sess.order {
		a := sess.apps[b]
		lp.s.mu.Lock()
		titles := sess.titles[b]
		lp.s.mu.Unlock()
		if titles == nil {
			titles = menuTitles(a.pid)
		}
		var keys []*Key
		for _, combo := range a.combos {
			keys = append(keys, keyFor(titles[combo], combo))
		}
		save(a.bundle, a.name, keys)
	}
	if i == learnMenus {
		pid, bundle, name, ok := frontApp()
		if !ok || bundle == "" {
			log.Printf("learn: couldn't see the front app (Accessibility permission?)")
			return
		}
		var keys []*Key
		for _, it := range parseMenus(appMenus(pid)) {
			keys = append(keys, keyFor(it.Title, it.Combo))
		}
		log.Printf("learn: %s has %d menu shortcuts", name, len(keys))
		save(bundle, name, keys)
	}
}
