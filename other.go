//go:build !darwin

package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Off macOS there is no focus watcher, so the daemon reads "bundle<TAB>title"
// lines from stdin and only logs key actions. Useful for testing the plumbing.
func watchFocus(_ time.Duration, out chan<- Focus) {
	log.Printf("not macOS: reading focus lines (bundle<TAB>title<TAB>url) from stdin")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if sc.Text() == "!lock" || sc.Text() == "!unlock" {
			fakeMu.Lock()
			fakeAway = sc.Text() == "!lock"
			fakeMu.Unlock()
			continue
		}
		if k, ok := strings.CutPrefix(sc.Text(), "!key "); ok {
			fakeMu.Lock()
			fakeKeys = append(fakeKeys, k)
			fakeMu.Unlock()
			continue
		}
		p := strings.SplitN(sc.Text(), "\t", 3)
		f := Focus{Bundle: p[0]}
		if len(p) > 1 {
			f.Title = p[1]
		}
		if len(p) > 2 {
			f.URL = p[2]
		}
		fakeMu.Lock()
		fakeFocus = f
		fakeMu.Unlock()
		out <- f
	}
	select {}
}

// Off macOS, keystrokes are only logged, and the clipboard and selection are
// stand-ins so macros can be tested end to end.
var (
	fakeTyped []string
	fakeClip  string
)

func postKey(code uint16, flags uint64) {
	log.Printf("key code=%d flags=%#x", code, flags)
	fakeMu.Lock()
	fakeTyped = append(fakeTyped, fmt.Sprintf("key:%d:%#x", code, flags))
	fakeMu.Unlock()
}

func typeText(s string) {
	log.Printf("type %q", s)
	fakeMu.Lock()
	fakeTyped = append(fakeTyped, "type:"+s)
	fakeMu.Unlock()
}

func clipGet() string {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return fakeClip
}

func clipSet(s string) {
	fakeMu.Lock()
	fakeClip = s
	fakeMu.Unlock()
}

var fakeAway bool

func screenAway() bool {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return fakeAway
}

func selectedText() string { return os.Getenv("MORPHPAD_FAKE_SELECTION") }

// Off macOS, learn mode is simulated for testing: a stdin line "!key cmd+t"
// counts as that shortcut pressed in the last focused app, whose menus are
// read from the file named in MORPHPAD_FAKE_MENUS.
var (
	fakeMu    sync.Mutex
	fakeFocus Focus
	fakeKeys  []string
)

func frontApp() (pid int, bundle, name string, ok bool) {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return 1, fakeFocus.Bundle, fakeFocus.Title, fakeFocus.Bundle != ""
}

func appMenus(pid int) string {
	b, _ := os.ReadFile(os.Getenv("MORPHPAD_FAKE_MENUS"))
	return string(b)
}

func learnStart() bool { return os.Getenv("MORPHPAD_FAKE_MENUS") != "" }

func learnNext() (uint16, uint64, bool) {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	for len(fakeKeys) > 0 {
		c := fakeKeys[0]
		fakeKeys = fakeKeys[1:]
		if code, flags, err := parseCombo(c); err == nil {
			return code, flags, true
		}
	}
	return 0, 0, false
}
