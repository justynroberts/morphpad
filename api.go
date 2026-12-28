package main

import (
	"crypto/hmac"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
)

// serveAPI is how your own apps and scripts drive tiles. It only listens on
// localhost and can only set display values or switch layout, never run a macro.
//
//	POST /set/<name>      body = the value (label\nsub\nstate, same shape as live output)
//	POST /goto/<layout>   pin a layout by name, or "auto"
//	GET  /state           what the pad is showing and every live value
func serveAPI(s *state, r *Runner, addr string) {
	if addr == "" || addr == "off" {
		return
	}
	// On loopback every caller is already you. Bound to anything wider, callers
	// have to present the pairing token.
	host, _, _ := net.SplitHostPort(addr)
	open := host == "127.0.0.1" || host == "localhost" || host == "::1"
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, q *http.Request) {
			if !open {
				want := tokenGet(s.cfg.dir)
				if want == "" || !hmac.Equal([]byte(q.Header.Get("X-Morphpad-Token")), []byte(want)) {
					http.Error(w, "token required", http.StatusUnauthorized)
					return
				}
			}
			h(w, q)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/set/", guard(func(w http.ResponseWriter, q *http.Request) {
		name := strings.TrimPrefix(q.URL.Path, "/set/")
		if !iconName.MatchString(name) {
			http.Error(w, "bad name", http.StatusBadRequest)
			return
		}
		v := q.URL.Query().Get("v")
		if q.Method == http.MethodPost {
			b, _ := io.ReadAll(io.LimitReader(q.Body, 4096))
			if len(b) > 0 {
				v = string(b)
			}
		}
		s.live.set(name, strings.TrimSpace(v))
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/goto/", guard(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		r.Goto(strings.TrimPrefix(q.URL.Path, "/goto/"))
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/state", guard(func(w http.ResponseWriter, q *http.Request) {
		s.mu.Lock()
		cur, pin, menu := s.current()
		out := map[string]any{"layout": cur.Name, "pinned": pin, "menu": menu,
			"focus": map[string]string{"bundle": s.lastFocus.Bundle, "title": s.lastFocus.Title, "url": s.lastFocus.URL}}
		s.mu.Unlock()
		out["values"] = s.live.snapshot()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}))
	if open {
		mountEditor(mux, s) // the editor writes macros, so it never leaves loopback
	}
	log.Printf("api and editor: http://%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Printf("api: %v (tiles fed by push won't update)", err)
	}
}

// browserURL asks a known browser for its active tab's URL.
func browserURL(bundle string) string {
	app, ok := browsers[bundle]
	if !ok {
		return ""
	}
	script := `tell application "` + app + `" to URL of active tab of front window`
	if strings.Contains(app, "Safari") {
		script = `tell application "` + app + `" to URL of front document`
	}
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
