package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// runWifi provisions the pad's WiFi over USB. Credentials are sent once and
// stored in the pad's flash; they never touch the config file.
func runWifi(args []string) {
	fs := flag.NewFlagSet("wifi", flag.ExitOnError)
	port := fs.String("port", "auto", "serial port of the pad (it has to be on USB for this)")
	ssid := fs.String("ssid", "", "network name")
	forget := fs.Bool("forget", false, "erase the stored network and go back to USB only")
	cfgPath := fs.String("config", "morphpad.json", "config file (its folder is where the pairing token is kept off macOS)")
	fs.Parse(args)
	dir := filepath.Dir(*cfgPath)
	if *ssid == "" && !*forget {
		fmt.Fprintln(os.Stderr, "usage: morphpad wifi -ssid NAME   |   morphpad wifi -forget")
		os.Exit(2)
	}
	pass := ""
	if !*forget {
		pass = promptHidden(fmt.Sprintf("WiFi password for %q: ", *ssid))
	}

	l := &Link{port: *port}
	c, name, err := l.dial()
	if err != nil {
		fmt.Fprintln(os.Stderr, "can't reach the pad:", err)
		os.Exit(1)
	}
	defer c.Close()
	fmt.Println("pad on", name)

	msgs := make(chan padMsg, 16)
	go func() {
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			var m padMsg
			if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &m) == nil {
				msgs <- m
			}
		}
		close(msgs)
	}()
	waitFor := func(t string, d time.Duration) (padMsg, bool) {
		deadline := time.After(d)
		for {
			select {
			case m, ok := <-msgs:
				if !ok {
					return padMsg{}, false
				}
				if m.T == t {
					return m, true
				}
			case <-deadline:
				return padMsg{}, false
			}
		}
	}

	// Opening the port reboots most ESP32 boards, so wait for it to come back.
	waitFor("hello", 6*time.Second)
	// Pair at the same time: a fresh token, stored here and handed to the pad
	// over the cable. From then on each side has to prove it holds it.
	token := ""
	if !*forget {
		var terr error
		if token, terr = tokenNew(dir); terr != nil {
			fmt.Fprintln(os.Stderr, "couldn't store a pairing token:", terr)
			os.Exit(1)
		}
	} else {
		tokenForget(dir)
	}
	b, _ := json.Marshal(map[string]string{"t": "wifi", "ssid": *ssid, "pass": pass, "token": token})
	if _, err := c.Write(append(b, '\n')); err != nil {
		fmt.Fprintln(os.Stderr, "write failed:", err)
		os.Exit(1)
	}
	if *forget {
		fmt.Println("stored network and pairing token erased, pad is USB only")
		return
	}
	fmt.Println("joining", *ssid, "...")
	m, ok := waitFor("wifi", 25*time.Second)
	if !ok || m.State != "up" {
		fmt.Fprintln(os.Stderr, "the pad couldn't join. Check the name and password, and that the network is 2.4GHz.")
		os.Exit(1)
	}
	fmt.Printf("joined and paired, pad is at %s\nset \"port\": \"auto,tcp:morphpad.local:7791\" in morphpad.json\n", m.IP)
}

func promptHidden(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	stty := func(arg string) {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		c.Run()
	}
	stty("-echo")
	s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	stty("echo")
	fmt.Fprintln(os.Stderr)
	return strings.TrimRight(s, "\r\n")
}
