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
	log.Printf("not macOS: reading focus lines (bundle<TAB>title) from stdin")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		b, t, _ := strings.Cut(sc.Text(), "\t")
		out <- Focus{Bundle: b, Title: t}
	}
	select {}
}

func postKey(code uint16, flags uint64) { log.Printf("key code=%d flags=%#x", code, flags) }
func typeText(s string)                 { log.Printf("type %q", s) }
