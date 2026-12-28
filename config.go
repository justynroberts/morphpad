package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Step is one action. Exactly one field is set.
type Step struct {
	Keys        string `json:"keys,omitempty"`        // "cmd+shift+k"
	Type        string `json:"type,omitempty"`        // literal text, \n presses Return
	Shell       string `json:"shell,omitempty"`       // run via zsh -lc
	Shortcut    string `json:"shortcut,omitempty"`    // macOS Shortcuts name
	AppleScript string `json:"applescript,omitempty"` // osascript -e
	Wait        int    `json:"wait,omitempty"`        // milliseconds
}

// Steps accepts either a single step object or an array of them.
type Steps []Step

func (s *Steps) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var a []Step
		if err := strict(b, &a); err != nil {
			return err
		}
		*s = a
		return nil
	}
	var one Step
	if err := strict(b, &one); err != nil {
		return err
	}
	*s = Steps{one}
	return nil
}

type Key struct {
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
	Tone  string `json:"tone,omitempty"`  // "", accent, warn, dim
	Icon  string `json:"icon,omitempty"`  // file name in icons/ without .png
	Color string `json:"color,omitempty"` // "#RRGGBB" tile fill, overrides tone
	Do    Steps  `json:"do"`
}

type Context struct {
	Title string `json:"title"` // regex against the window title
	Name  string `json:"name"`
	Keys  []*Key `json:"keys"`
	re    *regexp.Regexp
}

type App struct {
	Bundle   string    `json:"bundle"`
	Name     string    `json:"name"`
	Icon     string    `json:"icon,omitempty"` // shown in the layout menu
	Keys     []*Key    `json:"keys"`
	Contexts []Context `json:"contexts,omitempty"`
}

type Config struct {
	Port    string `json:"port"`  // auto, /dev/cu.xxx, or tcp:host:port
	Theme   string `json:"theme"` // dark | light
	Cols    int    `json:"cols"`  // keys per page = cols x rows
	Rows    int    `json:"rows"`
	PollMs  int    `json:"poll_ms"`
	Icons   string `json:"icons_dir"` // relative to the config file
	Default struct {
		Name string `json:"name"`
		Icon string `json:"icon,omitempty"`
		Keys []*Key `json:"keys"`
	} `json:"default"`
	Apps []App `json:"apps"`
}

const maxKeys = 32 // per layout, across all its pages

// Resolved is the layout that should be on the pad right now.
type Resolved struct {
	Sig  string // identity, used to skip redundant redraws
	Name string
	Icon string // for the menu
	Keys []*Key
}

func strict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// stripJSONC removes // and /* */ comments and trailing commas so the config
// can be hand edited without JSON being quite so annoying.
func stripJSONC(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inStr, esc := false, false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if inStr {
			out = append(out, c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			out = append(out, c)
		case c == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(in) && in[i+1] == '*':
			i += 2
			for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
				i++
			}
			i++
		case c == ']' || c == '}':
			j := len(out) - 1
			for j >= 0 && (out[j] == ' ' || out[j] == '\n' || out[j] == '\t' || out[j] == '\r') {
				j--
			}
			if j >= 0 && out[j] == ',' {
				out = append(out[:j], out[j+1:]...)
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}

func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := ParseConfig(raw)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(c.Icons) {
		c.Icons = filepath.Join(filepath.Dir(path), c.Icons)
	}
	return c, nil
}

var (
	iconName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func ParseConfig(raw []byte) (*Config, error) {
	c := &Config{Port: "auto", Theme: "dark", Cols: 2, Rows: 2, PollMs: 200, Icons: "icons"}
	if err := strict(stripJSONC(raw), c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if c.Cols < 1 || c.Rows < 1 || c.Cols*c.Rows > 16 {
		return nil, fmt.Errorf("config: grid %dx%d not supported (max 16 keys per page)", c.Cols, c.Rows)
	}
	if c.Theme != "dark" && c.Theme != "light" {
		return nil, fmt.Errorf("config: theme must be dark or light")
	}
	if c.PollMs < 50 {
		c.PollMs = 50
	}
	if c.Default.Name == "" {
		c.Default.Name = "Desktop"
	}
	if c.Default.Icon == "" {
		c.Default.Icon = "house"
	}
	if err := c.checkKeys("default", c.Default.Keys); err != nil {
		return nil, err
	}
	for i := range c.Apps {
		a := &c.Apps[i]
		if a.Bundle == "" {
			return nil, fmt.Errorf("config: apps[%d] has no bundle id", i)
		}
		if a.Name == "" {
			a.Name = a.Bundle
		}
		if a.Icon == "" {
			a.Icon = "app-window"
		}
		if err := c.checkKeys(a.Name, a.Keys); err != nil {
			return nil, err
		}
		for j := range a.Contexts {
			x := &a.Contexts[j]
			pat := x.Title
			if !strings.HasPrefix(pat, "(?") {
				pat = "(?i)" + pat
			}
			re, err := regexp.Compile(pat)
			if err != nil {
				return nil, fmt.Errorf("config: %s context %q: %w", a.Name, x.Name, err)
			}
			x.re = re
			if err := c.checkKeys(a.Name+" / "+x.Name, x.Keys); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func (c *Config) checkKeys(where string, keys []*Key) error {
	if len(keys) > maxKeys {
		return fmt.Errorf("config: %s has %d keys, a layout holds at most %d", where, len(keys), maxKeys)
	}
	for i, k := range keys {
		if k == nil {
			continue
		}
		switch k.Tone {
		case "", "accent", "warn", "dim":
		default:
			return fmt.Errorf("config: %s key %d: unknown tone %q", where, i, k.Tone)
		}
		if k.Icon != "" && !iconName.MatchString(k.Icon) {
			return fmt.Errorf("config: %s key %d: icon %q should be a plain name like git-branch", where, i, k.Icon)
		}
		if k.Color != "" && !hexColor.MatchString(k.Color) {
			return fmt.Errorf("config: %s key %d: color %q should look like #1F6FEB", where, i, k.Color)
		}
		for _, s := range k.Do {
			if err := s.validate(); err != nil {
				return fmt.Errorf("config: %s key %d (%s): %w", where, i, k.Label, err)
			}
		}
	}
	return nil
}

// Resolve picks the layout for the focused app and window title. First
// matching context wins, then the app's base layout, then the default.
func (c *Config) Resolve(bundle, title string) Resolved {
	for i := range c.Apps {
		a := &c.Apps[i]
		if a.Bundle != bundle {
			continue
		}
		for j := range a.Contexts {
			x := &a.Contexts[j]
			if x.re.MatchString(title) {
				return Resolved{Sig: fmt.Sprintf("a%d/c%d", i, j), Name: a.Name + " / " + x.Name, Keys: x.Keys}
			}
		}
		return Resolved{Sig: fmt.Sprintf("a%d", i), Name: a.Name, Keys: a.Keys}
	}
	return Resolved{Sig: "default", Name: c.Default.Name, Keys: c.Default.Keys}
}

// All lists every layout in the config, in menu order.
func (c *Config) All() []Resolved {
	out := []Resolved{{Sig: "default", Name: c.Default.Name, Icon: c.Default.Icon, Keys: c.Default.Keys}}
	for i := range c.Apps {
		a := &c.Apps[i]
		out = append(out, Resolved{Sig: fmt.Sprintf("a%d", i), Name: a.Name, Icon: a.Icon, Keys: a.Keys})
		for j := range a.Contexts {
			x := &a.Contexts[j]
			out = append(out, Resolved{Sig: fmt.Sprintf("a%d/c%d", i, j), Name: a.Name + " / " + x.Name, Icon: a.Icon, Keys: x.Keys})
		}
	}
	return out
}
