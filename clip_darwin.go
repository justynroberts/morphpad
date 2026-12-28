//go:build darwin

package main

import (
	"os/exec"
	"strings"
	"time"
)

func clipGet() string {
	out, _ := exec.Command("pbpaste").Output()
	return string(out)
}

func clipSet(s string) {
	c := exec.Command("pbcopy")
	c.Stdin = strings.NewReader(s)
	c.Run()
}

// selectedText copies the selection out of the front app and puts the
// clipboard back. Only plain text survives the round trip: an image on the
// clipboard is lost.
func selectedText() string {
	old := clipGet()
	clipSet("")
	postKey(keyCodes["c"], flagCmd)
	time.Sleep(180 * time.Millisecond)
	sel := clipGet()
	clipSet(old)
	return sel
}
