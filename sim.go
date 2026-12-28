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
)

// runSim is a stand-in for the hardware: it speaks the pad protocol over TCP
// and draws layouts in the terminal. Type a key number and Return to press it.
func runSim(args []string) {
	fs := flag.NewFlagSet("sim", flag.ExitOnError)
	addr := fs.String("listen", "127.0.0.1:7791", "listen address")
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
			n, err := strconv.Atoi(strings.TrimSpace(in.Text()))
			if err != nil {
				continue
			}
			mu.Lock()
			if conn != nil {
				fmt.Fprintf(conn, "{\"t\":\"press\",\"i\":%d,\"id\":%d}\n", n-1, curID)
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
		fmt.Fprintln(c, `{"t":"hello","w":320,"h":240,"fw":"sim"}`)
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			var l wireLayout
			if json.Unmarshal(sc.Bytes(), &l) != nil {
				continue
			}
			switch l.T {
			case "ping":
				fmt.Fprintln(c, `{"t":"pong"}`)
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
		}
		mu.Lock()
		conn = nil
		mu.Unlock()
		fmt.Println("(daemon disconnected)")
	}
}

func drawSim(l wireLayout) {
	const w = 16
	line := strings.Repeat("+"+strings.Repeat("-", w), l.Cols) + "+"
	fmt.Printf("\n%s  [%s, id %d]\n", strings.ToUpper(l.Name), l.Theme, l.ID)
	for r := 0; r < l.Rows; r++ {
		fmt.Println(line)
		top, bot := "", ""
		for c := 0; c < l.Cols; c++ {
			i := r*l.Cols + c
			a, b := "", ""
			if i < len(l.Keys) && l.Keys[i] != nil {
				mark := [...]string{" ", "*", "!", "."}[l.Keys[i].C&3]
				a = fmt.Sprintf("%2d%s%s", i+1, mark, l.Keys[i].L)
				b = "    " + l.Keys[i].S
			}
			top += fmt.Sprintf("|%-*.*s", w, w, a)
			bot += fmt.Sprintf("|%-*.*s", w, w, b)
		}
		fmt.Println(top + "|")
		fmt.Println(bot + "|")
	}
	fmt.Println(line)
}
