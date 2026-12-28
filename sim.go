package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// runSim is a stand-in for the hardware: it speaks the pad protocol over TCP
// and draws layouts in the terminal, all pages at once. Type a key number and
// Return to press it, h3 to long-press key 3, or m for the menu button.
// A ~ after a key number marks a key with a hold action.
func runSim(args []string) {
	fs := flag.NewFlagSet("sim", flag.ExitOnError)
	addr := fs.String("listen", "127.0.0.1:7791", "listen address")
	token := fs.String("token", "", "act as a paired pad holding this token")
	fs.Parse(args)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("sim pad listening on %s. Start the daemon with -port tcp:%s\n", *addr, *addr)

	var mu sync.Mutex
	var conn net.Conn
	curID := 0
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			txt := strings.TrimSpace(in.Text())
			if txt == "m" {
				mu.Lock()
				if conn != nil {
					fmt.Fprintf(conn, "{\"t\":\"menu\",\"id\":%d}\n", curID)
				}
				mu.Unlock()
				continue
			}
			hold := strings.HasPrefix(txt, "h")
			n, err := strconv.Atoi(strings.TrimPrefix(txt, "h"))
			if err != nil {
				continue
			}
			mu.Lock()
			if conn != nil {
				fmt.Fprintf(conn, "{\"t\":\"press\",\"i\":%d,\"id\":%d,\"hold\":%v}\n", n-1, curID, hold)
			}
			mu.Unlock()
		}
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		mu.Lock()
		conn = c
		mu.Unlock()
		nonce := fmt.Sprintf("%016x", time.Now().UnixNano())
		authed := *token == ""
		fmt.Fprintf(c, "{\"t\":\"hello\",\"w\":320,\"h\":240,\"fw\":\"sim\",\"ic\":40,\"auth\":%v,\"n\":\"%s\"}\n", *token != "", nonce)
		nIcons := 0
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			var l wireLayout
			if json.Unmarshal(sc.Bytes(), &l) != nil {
				continue
			}
			if !authed {
				var a struct{ T, Mac, N string }
				json.Unmarshal(sc.Bytes(), &a)
				if a.T != "auth" {
					continue // a real pad ignores everything until the host proves itself
				}
				if a.Mac != hmacHex(*token, nonce) {
					fmt.Println("(host failed to authenticate, hanging up)")
					c.Close()
					break
				}
				authed = true
				fmt.Println("(host authenticated)")
				fmt.Fprintf(c, "{\"t\":\"authok\",\"mac\":\"%s\"}\n", hmacHex(*token, a.N))
				continue
			}
			switch l.T {
			case "blank":
				var b struct{ On bool }
				json.Unmarshal(sc.Bytes(), &b)
				fmt.Printf("  (screen %s)\n", map[bool]string{true: "off: Mac locked or asleep", false: "back on"}[b.On])
			case "ping":
				fmt.Fprintln(c, `{"t":"pong"}`)
			case "key":
				var k wireKeyUpdate
				if json.Unmarshal(sc.Bytes(), &k) == nil {
					bg := ""
					if k.Bg != nil {
						bg = fmt.Sprintf(" #%06X", *k.Bg)
					}
					fmt.Printf("  key %d -> %q / %q [%s] tone %d%s\n", k.I+1, k.L, k.S, k.Ic, k.C, bg)
				}
			case "icon":
				nIcons++
			case "iconclear":
				nIcons = 0
			case "wifi":
				fmt.Fprintln(c, `{"t":"wifi","state":"up","ip":"127.0.0.1"}`)
			}
			if l.T != "layout" {
				continue
			}
			mu.Lock()
			curID = l.ID
			mu.Unlock()
			drawSim(l)
			fmt.Printf("  (%d icons cached)\n", nIcons)
		}
		mu.Lock()
		conn = nil
		mu.Unlock()
		fmt.Println("(daemon disconnected)")
	}
}

func drawSim(l wireLayout) {
	const w = 18
	per := l.Cols * l.Rows
	pages := (len(l.Keys) + per - 1) / per
	if pages < 1 {
		pages = 1
	}
	line := strings.Repeat("+"+strings.Repeat("-", w), l.Cols) + "+"
	flags := ""
	if l.Pin {
		flags += " PIN"
	}
	if l.Menu {
		flags += " MENU"
	}
	fmt.Printf("\n%s%s  [%s, id %d, %d page(s)]\n", strings.ToUpper(l.Name), flags, l.Theme, l.ID, pages)
	for pg := 0; pg < pages; pg++ {
		for r := 0; r < l.Rows; r++ {
			fmt.Println(line)
			top, bot := "", ""
			for c := 0; c < l.Cols; c++ {
				i := pg*per + r*l.Cols + c
				a, b := "", ""
				if i < len(l.Keys) && l.Keys[i] != nil {
					mark := [...]string{" ", "*", "!", "."}[l.Keys[i].C&3]
					if l.Keys[i].H {
						mark += "~"
					}
					a = fmt.Sprintf("%2d%s%s", i+1, mark, l.Keys[i].L)
					b = "    " + l.Keys[i].S
					if l.Keys[i].Ic != "" {
						b = "   [" + l.Keys[i].Ic + "]"
					}
				}
				top += fmt.Sprintf("|%-*.*s", w, w, a)
				bot += fmt.Sprintf("|%-*.*s", w, w, b)
			}
			fmt.Println(top + "|")
			fmt.Println(bot + "|")
		}
		fmt.Println(line)
		fmt.Printf("  [ < ]  [ menu: m ]  [ > ]   page %d/%d\n", pg+1, pages)
	}
}
