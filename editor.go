package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The visual editor: a small web app served by the daemon on its local API
// port. It reads and writes the files in layouts/, and every save goes through
// the same validation as a hand edit, so the editor can't write a config the
// daemon would reject.

//go:embed all:editor/dist
var editorFS embed.FS

var layoutFile = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.json$`)

type layoutInfo struct {
	File    string `json:"file"`
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Kind    string `json:"kind"` // default, app, web, window, folder
	Match   string `json:"match"`
	Keys    int    `json:"keys"`
	Problem string `json:"problem,omitempty"`
}

func describeLayout(file string, fl *fileLayout) layoutInfo {
	li := layoutInfo{File: file, Name: fl.Name, Icon: fl.Icon, Keys: len(fl.Keys)}
	if li.Name == "" {
		li.Name = strings.TrimSuffix(file, ".json")
	}
	bundle := fl.Bundle
	if bundle == "" && len(fl.Bundles) > 0 {
		bundle = fl.Bundles[0]
	}
	switch {
	case fl.Default:
		li.Kind, li.Match = "default", "any app without its own layout"
	case fl.URL != "":
		li.Kind, li.Match = "web", fl.URL
	case fl.Title != "":
		li.Kind, li.Match = "window", fl.Title
	case bundle != "":
		li.Kind, li.Match = "app", bundle
	default:
		li.Kind, li.Match = "folder", "opened with a goto step or the menu"
	}
	return li
}

// localOnly keeps the editor's endpoints to this machine's own browser. The
// Host check defeats DNS rebinding; requiring a custom header on writes
// defeats a web page elsewhere posting to localhost, because a browser won't
// send that header cross-origin without a CORS grant we never give.
func localOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		host, _, err := net.SplitHostPort(q.Host)
		if err != nil {
			host = q.Host
		}
		if host != "127.0.0.1" && host != "localhost" && host != "[::1]" && host != "::1" {
			http.Error(w, "the editor is only served to this machine", http.StatusForbidden)
			return
		}
		if q.Method != http.MethodGet && q.Header.Get("X-Morphpad-Editor") != "1" {
			http.Error(w, "missing editor header", http.StatusForbidden)
			return
		}
		h(w, q)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func mountEditor(mux *http.ServeMux, s *state) {
	conf := func() *Config {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cfg
	}

	mux.HandleFunc("/api/meta", localOnly(func(w http.ResponseWriter, q *http.Request) {
		c := conf()
		s.mu.Lock()
		f := s.lastFocus
		s.mu.Unlock()
		_, _, app, _ := frontApp()
		var names, providers, folders []string
		for _, r := range c.All() {
			names = append(names, r.Name)
		}
		for i := range c.Layouts {
			folders = append(folders, c.Layouts[i].Name)
		}
		for p := range c.AI.Providers {
			providers = append(providers, p)
		}
		sort.Strings(providers)
		writeJSON(w, map[string]any{"cols": c.Cols, "rows": c.Rows, "theme": c.Theme, "maxKeys": maxKeys,
			"layouts": names, "folders": folders, "providers": providers,
			"focus": map[string]string{"bundle": f.Bundle, "title": f.Title, "url": f.URL, "app": app}})
	}))

	mux.HandleFunc("/api/icons", localOnly(func(w http.ResponseWriter, q *http.Request) {
		files, _ := filepath.Glob(filepath.Join(conf().Icons, "*.png"))
		names := make([]string, 0, len(files))
		for _, f := range files {
			names = append(names, strings.TrimSuffix(filepath.Base(f), ".png"))
		}
		writeJSON(w, names)
	}))
	mux.HandleFunc("/icons/", localOnly(func(w http.ResponseWriter, q *http.Request) {
		name := strings.TrimSuffix(strings.TrimPrefix(q.URL.Path, "/icons/"), ".png")
		if !iconName.MatchString(name) {
			http.NotFound(w, q)
			return
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		http.ServeFile(w, q, filepath.Join(conf().Icons, name+".png"))
	}))

	readLayout := func(c *Config, file string) (*fileLayout, error) {
		raw, err := os.ReadFile(filepath.Join(c.LayoutsDir, file))
		if err != nil {
			return nil, err
		}
		var fl fileLayout
		if err := strict(stripJSONC(raw), &fl); err != nil {
			return nil, err
		}
		return &fl, nil
	}

	// save writes the file, reloads the whole config to prove it's valid, and
	// puts things back exactly as they were if it isn't.
	save := func(c *Config, file string, body []byte) error {
		path := filepath.Join(c.LayoutsDir, file)
		old, readErr := os.ReadFile(path)
		if err := os.MkdirAll(c.LayoutsDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
		if _, err := LoadConfig(c.path); err != nil {
			if readErr == nil {
				os.WriteFile(path, old, 0o644)
			} else {
				os.Remove(path)
			}
			return err
		}
		return nil
	}

	mux.HandleFunc("/api/layouts", localOnly(func(w http.ResponseWriter, q *http.Request) {
		c := conf()
		switch q.Method {
		case http.MethodGet:
			files, _ := filepath.Glob(filepath.Join(c.LayoutsDir, "*.json"))
			sort.Strings(files)
			out := []layoutInfo{}
			for _, f := range files {
				base := filepath.Base(f)
				fl, err := readLayout(c, base)
				if err != nil {
					out = append(out, layoutInfo{File: base, Name: base, Kind: "folder", Problem: err.Error()})
					continue
				}
				out = append(out, describeLayout(base, fl))
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].Kind == "default" && out[j].Kind != "default" })
			writeJSON(w, out)
		case http.MethodPost:
			var fl fileLayout
			body, _ := io.ReadAll(io.LimitReader(q.Body, 1<<20))
			if err := strict(body, &fl); err != nil || strings.TrimSpace(fl.Name) == "" {
				http.Error(w, "a layout needs a name", http.StatusBadRequest)
				return
			}
			file := slug(fl.Name) + ".json"
			if _, err := os.Stat(filepath.Join(c.LayoutsDir, file)); err == nil {
				http.Error(w, "there's already a layout file called "+file, http.StatusConflict)
				return
			}
			if fl.Keys == nil {
				fl.Keys = []*Key{}
			}
			out, _ := json.MarshalIndent(fl, "", "  ")
			if err := save(c, file, append(out, '\n')); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, describeLayout(file, &fl))
		default:
			http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/api/layouts/", localOnly(func(w http.ResponseWriter, q *http.Request) {
		c := conf()
		file := strings.TrimPrefix(q.URL.Path, "/api/layouts/")
		if !layoutFile.MatchString(file) {
			http.Error(w, "bad layout file name", http.StatusBadRequest)
			return
		}
		switch q.Method {
		case http.MethodGet:
			fl, err := readLayout(c, file)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			if fl.Keys == nil {
				fl.Keys = []*Key{}
			}
			writeJSON(w, fl)
		case http.MethodPut:
			var fl fileLayout
			body, _ := io.ReadAll(io.LimitReader(q.Body, 1<<20))
			if err := strict(body, &fl); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			out, _ := json.MarshalIndent(fl, "", "  ")
			if err := save(c, file, append(out, '\n')); err != nil {
				http.Error(w, strings.TrimPrefix(err.Error(), "config: "), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			path := filepath.Join(c.LayoutsDir, file)
			old, err := os.ReadFile(path)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			os.Remove(path)
			// Something may still point at it (a goto, a "use"): refuse rather than break the config.
			if _, err := LoadConfig(c.path); err != nil {
				os.WriteFile(path, old, 0o644)
				http.Error(w, fmt.Sprintf("can't delete: %v", err), http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "GET, PUT or DELETE", http.StatusMethodNotAllowed)
		}
	}))

	dist, err := fs.Sub(editorFS, "editor/dist")
	if err != nil {
		return
	}
	mux.Handle("/", http.FileServer(http.FS(dist)))
}
