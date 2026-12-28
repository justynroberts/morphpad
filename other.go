//go:build !darwin

package main

import (
	"bufio"
	"log"
	"os"
	"strings"
	"time"
)

// Off macOS there is no focus watcher, so the daemon reads "bundle<TAB>title"
// lines from stdin and only logs key actions. Useful for testing the plumbing.
func watchFocus(_ time.Duration, out chan<- Focus) {
	log.Printf("not macOS: reading focus lines (bundle<TAB>title<TAB>url) from stdin")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		p := strings.SplitN(sc.Text(), "\t", 3)
		f := Focus{Bundle: p[0]}
		if len(p) > 1 {
			f.Title = p[1]
		}
		if len(p) > 2 {
			f.URL = p[2]
		}
		out <- f
	}
	select {}
}

func postKey(code uint16, flags uint64) { log.Printf("key code=%d flags=%#x", code, flags) }
func typeText(s string)                 { log.Printf("type %q", s) }

// Learn mode reads the menu bar and keyboard through macOS APIs.
func frontApp() (pid int, bundle, name string, ok bool) { return 0, "", "", false }
func appMenus(pid int) string                           { return "" }
func learnStart() bool                                  { return false }
func learnNext() (uint16, uint64, bool)                 { return 0, 0, false }
