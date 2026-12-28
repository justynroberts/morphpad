package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Wire protocol: newline delimited JSON, 230400 8N1 on serial.
//
//	host -> pad  {"t":"layout","id":7,"name":"Terminal / vim","cols":4,"rows":3,
//	              "theme":"dark","keys":[{"l":"save","s":":w","c":1},null,...]}
//	host -> pad  {"t":"key","id":7,"i":3,"l":"main","s":"2 changed","c":1}   (one tile changed)
//	host -> pad  {"t":"icon","n":"git-branch","w":40,"h":40,"d":"<base64 1-bit mask>"}
//	host -> pad  {"t":"iconclear"}
//	host -> pad  {"t":"ping"}
//	pad  -> host {"t":"hello","w":320,"h":240,"fw":"0.1.0"}
//	pad  -> host {"t":"press","i":3,"id":7}     (i counts across pages; "hold":true for a long press)
//	pad  -> host {"t":"menu","id":7}            (menu button)
//	pad  -> host {"t":"pong"}
//	host -> pad  {"t":"blank","on":true}        (Mac locked or asleep: screen off, touches ignored)
//	over TCP, when paired:  hello carries "auth":true,"n":<nonce>;  host -> {"t":"auth","mac":..,"n":..};  pad -> {"t":"authok","mac":..}
//	host -> pad  {"t":"wifi","ssid":"..","pass":".."}   (USB only, stored on the pad)
//	pad  -> host {"t":"wifi","state":"up","ip":"192.168.1.40"}
type padMsg struct {
	T     string `json:"t"`
	I     int    `json:"i"`
	ID    int    `json:"id"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	FW    string `json:"fw"`
	State string `json:"state"`
	IP    string `json:"ip"`
	Ic    int    `json:"ic"`   // icon size in pixels the pad wants
	Hold  bool   `json:"hold"` // the press was a long press
	Auth  bool   `json:"auth"` // hello: the pad has a pairing token and expects proof
	N     string `json:"n"`    // hello: the pad's nonce
	Mac   string `json:"mac"`  // authok: the pad's proof
}

type wireKey struct {
	L  string `json:"l"`
	S  string `json:"s,omitempty"`
	C  int    `json:"c,omitempty"`
	Ic string `json:"ic,omitempty"` // icon name, sent beforehand in an icon message
	Bg *int   `json:"bg,omitempty"` // 0xRRGGBB tile fill
	H  bool   `json:"h,omitempty"`  // has a hold action: the pad waits for release before sending a tap
}

type wireLayout struct {
	T     string     `json:"t"`
	ID    int        `json:"id"`
	Name  string     `json:"name"`
	Cols  int        `json:"cols"`
	Rows  int        `json:"rows"`
	Theme string     `json:"theme"`
	Keys  []*wireKey `json:"keys"`
	Dim   int        `json:"dim,omitempty"`  // seconds idle before the backlight dims
	Br    int        `json:"br,omitempty"`   // backlight level
	Sw    bool       `json:"sw,omitempty"`   // swipe paging on
	Pin   bool       `json:"pin,omitempty"`  // a layout is pinned, focus changes are ignored
	Menu  bool       `json:"menu,omitempty"` // this is the layout picker
}

var tones = map[string]int{"": 0, "accent": 1, "warn": 2, "dim": 3}

// wireKeyUpdate restyles one tile in place, for live keys.
type wireKeyUpdate struct {
	T  string `json:"t"`
	ID int    `json:"id"`
	I  int    `json:"i"`
	wireKey
}

func toWire(k *Key, haveIcon map[string]bool) *wireKey {
	wk := &wireKey{L: padText(k.Label), S: padText(k.Sub), C: tones[k.Tone], H: len(k.Hold) > 0}
	if haveIcon[k.Icon] {
		wk.Ic = k.Icon
	}
	if k.Color != "" {
		v, _ := strconv.ParseInt(k.Color[1:], 16, 32)
		bg := int(v)
		wk.Bg = &bg
	}
	return wk
}

// encodeLayout sends every key of the layout. cols x rows is the size of one
// page; the pad pages through the rest itself with its back/forward buttons.
func encodeLayout(c *Config, r Resolved, id int, pin, menu bool, haveIcon map[string]bool) []byte {
	w := wireLayout{T: "layout", ID: id, Name: padTextN(r.Name, 40), Cols: c.Cols, Rows: c.Rows, Theme: c.Theme, Dim: c.Dim, Br: c.Brightness, Sw: c.Swipe, Pin: pin, Menu: menu}
	for _, k := range r.Keys {
		if k == nil || k.Label == "" {
			w.Keys = append(w.Keys, nil)
			continue
		}
		w.Keys = append(w.Keys, toWire(k, haveIcon))
	}
	b, _ := json.Marshal(w)
	return b
}

func encodeKey(k *Key, id, i int, haveIcon map[string]bool) []byte {
	b, _ := json.Marshal(wireKeyUpdate{T: "key", ID: id, I: i, wireKey: *toWire(k, haveIcon)})
	return b
}

func hmacHex(key, msg string) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(msg))
	return hex.EncodeToString(h.Sum(nil))
}

// handshake authenticates a pad reached over the network. Each side proves it
// holds the pairing token by signing the other's nonce, so the token itself
// never crosses the wire. It reports whether m should be passed on. USB links
// skip all this: the cable is the proof.
//
// This stops other devices on the network from driving the pad or posing as
// it. It is not encryption: tile labels still travel in the clear.
func (l *Link) handshake(c io.ReadWriteCloser, m *padMsg) bool {
	token := ""
	if l.Token != nil {
		token = l.Token()
	}
	switch {
	case m.T == "hello":
		l.authed = false
		if token == "" && !m.Auth {
			l.authed = true // nobody has set up pairing; behave as before
			return true
		}
		if token == "" {
			log.Printf("pad: it expects a pairing token and this Mac has none. Run `morphpad wifi -ssid ...` over USB to pair again.")
			c.Close()
			return false
		}
		if !m.Auth {
			log.Printf("pad: something answered without a pairing token, refusing it. If that's your pad, pair it again over USB.")
			c.Close()
			return false
		}
		b := make([]byte, 16)
		rand.Read(b)
		l.nonce = hex.EncodeToString(b)
		held := *m
		l.pending = &held
		l.Send([]byte(fmt.Sprintf(`{"t":"auth","mac":"%s","n":"%s"}`, hmacHex(token, m.N), l.nonce)))
		return false
	case m.T == "authok":
		if l.pending == nil || !hmac.Equal([]byte(m.Mac), []byte(hmacHex(token, l.nonce))) {
			log.Printf("pad: failed to prove it holds the pairing token, refusing it")
			c.Close()
			return false
		}
		l.authed = true
		*m, l.pending = *l.pending, nil
		return true // deliver the hello we held back
	}
	return l.authed
}

// Link keeps a connection to the pad alive and reconnects when it drops.
type Link struct {
	port   string
	mu     sync.Mutex
	conn   io.ReadWriteCloser
	isTCP  bool
	lastRx atomic.Int64
	Token  func() string // pairing token, "" if none

	authed    bool
	nonce     string
	pending   *padMsg // the pad's hello, held back until it has proved itself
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

// dial tries each comma separated candidate in order, so
// "auto,tcp:morphpad.local:7791" means USB when plugged in, WiFi otherwise.
func (l *Link) dial() (io.ReadWriteCloser, string, error) {
	var lastErr error
	for _, p := range strings.Split(l.port, ",") {
		p = strings.TrimSpace(p)
		var c io.ReadWriteCloser
		var err error
		if strings.HasPrefix(p, "tcp:") {
			c, err = net.DialTimeout("tcp", strings.TrimPrefix(p, "tcp:"), 2*time.Second)
		} else {
			if p == "" || p == "auto" {
				p, err = findPort()
			}
			if err == nil {
				c, err = openSerial(p, 230400)
			}
		}
		if err == nil {
			return c, p, nil
		}
		lastErr = err
	}
	return nil, "", lastErr
}

// Ping keeps the pad's host indicator lit and, over TCP, notices a pad that
// has gone away. A powered-off pad never closes its socket, so silence is the
// only signal we get.
func (l *Link) Ping() {
	l.mu.Lock()
	c := l.conn
	stale := c != nil && l.isTCP && time.Since(time.Unix(0, l.lastRx.Load())) > 10*time.Second
	l.mu.Unlock()
	if stale {
		log.Printf("pad: no reply for 10s, reconnecting")
		c.Close()
		return
	}
	l.Send([]byte(`{"t":"ping"}`))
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
		l.lastRx.Store(time.Now().UnixNano())
		l.mu.Lock()
		l.conn = c
		l.isTCP = strings.HasPrefix(name, "tcp:")
		l.authed, l.pending = false, nil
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
			if json.Unmarshal([]byte(line), &m) != nil || m.T == "" {
				continue
			}
			l.lastRx.Store(time.Now().UnixNano())
			if l.isTCP && !l.handshake(c, &m) {
				continue
			}
			if l.OnMsg != nil {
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
