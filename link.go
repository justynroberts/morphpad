package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Wire protocol: newline delimited JSON, 115200 8N1 on serial.
//
//	host -> pad  {"t":"layout","id":7,"name":"Terminal / vim","cols":4,"rows":3,
//	              "theme":"dark","keys":[{"l":"save","s":":w","c":1},null,...]}
//	host -> pad  {"t":"ping"}
//	pad  -> host {"t":"hello","w":320,"h":240,"fw":"0.1.0"}
//	pad  -> host {"t":"press","i":3,"id":7}
type padMsg struct {
	T  string `json:"t"`
	I  int    `json:"i"`
	ID int    `json:"id"`
	W  int    `json:"w"`
	H  int    `json:"h"`
	FW string `json:"fw"`
}

type wireKey struct {
	L string `json:"l"`
	S string `json:"s,omitempty"`
	C int    `json:"c,omitempty"`
}

type wireLayout struct {
	T     string     `json:"t"`
	ID    int        `json:"id"`
	Name  string     `json:"name"`
	Cols  int        `json:"cols"`
	Rows  int        `json:"rows"`
	Theme string     `json:"theme"`
	Keys  []*wireKey `json:"keys"`
}

var tones = map[string]int{"": 0, "accent": 1, "warn": 2, "dim": 3}

func encodeLayout(c *Config, r Resolved, id int) []byte {
	w := wireLayout{T: "layout", ID: id, Name: r.Name, Cols: c.Cols, Rows: c.Rows, Theme: c.Theme}
	for _, k := range r.Keys {
		if k == nil || k.Label == "" {
			w.Keys = append(w.Keys, nil)
			continue
		}
		w.Keys = append(w.Keys, &wireKey{L: k.Label, S: k.Sub, C: tones[k.Tone]})
	}
	b, _ := json.Marshal(w)
	return b
}

// Link keeps a connection to the pad alive and reconnects when it drops.
type Link struct {
	port      string
	mu        sync.Mutex
	conn      io.ReadWriteCloser
	OnConnect func()
	OnMsg     func(padMsg)
}

func findPort() (string, error) {
	for _, g := range []string{"/dev/cu.usbserial-*", "/dev/cu.wchusbserial*", "/dev/cu.usbmodem*", "/dev/cu.SLAB_USBtoUART*", "/dev/ttyUSB*", "/dev/ttyACM*"} {
		if m, _ := filepath.Glob(g); len(m) > 0 {
			return m[0], nil
		}
	}
	return "", fmt.Errorf("no USB serial device found")
}

func (l *Link) dial() (io.ReadWriteCloser, string, error) {
	p := l.port
	if strings.HasPrefix(p, "tcp:") {
		c, err := net.DialTimeout("tcp", strings.TrimPrefix(p, "tcp:"), 2*time.Second)
		return c, p, err
	}
	if p == "" || p == "auto" {
		var err error
		if p, err = findPort(); err != nil {
			return nil, "", err
		}
	}
	c, err := openSerial(p, 115200)
	return c, p, err
}

func (l *Link) Send(b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return
	}
	if _, err := l.conn.Write(append(b, '\n')); err != nil {
		l.conn.Close()
	}
}

func (l *Link) Run() {
	lastErr := ""
	for {
		c, name, err := l.dial()
		if err != nil {
			if err.Error() != lastErr {
				log.Printf("pad: %v (retrying)", err)
				lastErr = err.Error()
			}
			time.Sleep(2 * time.Second)
			continue
		}
		lastErr = ""
		log.Printf("pad: connected on %s", name)
		l.mu.Lock()
		l.conn = c
		l.mu.Unlock()
		if l.OnConnect != nil {
			l.OnConnect()
		}
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			// The ESP32 boot ROM chatters on the same UART; skip anything that isn't ours.
			if !strings.HasPrefix(line, "{") {
				continue
			}
			var m padMsg
			if json.Unmarshal([]byte(line), &m) == nil && m.T != "" && l.OnMsg != nil {
				l.OnMsg(m)
			}
		}
		l.mu.Lock()
		c.Close()
		l.conn = nil
		l.mu.Unlock()
		log.Printf("pad: disconnected")
		time.Sleep(time.Second)
	}
}
