package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Step is one action in a macro. Exactly one action field is set; "as",
// "ignore_error" and the options that belong to an action ride alongside it.
// Text fields can use {{variables}}: see macro.go.
type Step struct {
	Keys        string `json:"keys,omitempty"`        // "cmd+shift+k"
	Type        string `json:"type,omitempty"`        // literal text, \n presses Return
	Shell       string `json:"shell,omitempty"`       // run via zsh -lc; output can be captured
	Shortcut    string `json:"shortcut,omitempty"`    // macOS Shortcuts name
	AppleScript string `json:"applescript,omitempty"` // osascript -e; output can be captured
	Wait        int    `json:"wait,omitempty"`        // milliseconds
	Open        string `json:"open,omitempty"`        // app name, as in `open -a`
	URL         string `json:"url,omitempty"`         // opened in the default browser
	Goto        string `json:"goto,omitempty"`        // pin another layout by name, or "auto"
	Copy        string `json:"copy,omitempty"`        // put text on the clipboard
	Paste       string `json:"paste,omitempty"`       // paste text into the front app, clipboard restored after
	Notify      string `json:"notify,omitempty"`      // macOS notification
	Stop        string `json:"stop,omitempty"`        // end the macro here, with a reason for the log

	AI     string `json:"ai,omitempty"`     // prompt for a model; the answer is the step's output
	With   string `json:"with,omitempty"`   // which provider from the config's "ai" block
	Model  string `json:"model,omitempty"`  // override the provider's model (HTTP providers)
	System string `json:"system,omitempty"` // system prompt

	Ask     string   `json:"ask,omitempty"`     // question shown on the pad; the pick is the output
	Choices []string `json:"choices,omitempty"` // tiles to pick from

	If      string `json:"if,omitempty"`      // a value, usually a {{variable}}
	Matches string `json:"matches,omitempty"` // regex it must match; without it, "non-empty and not false/0/no/off"
	Then    Steps  `json:"then,omitempty"`
	Else    Steps  `json:"else,omitempty"`

	Repeat int   `json:"repeat,omitempty"` // run "steps" this many times
	Steps  Steps `json:"steps,omitempty"`

	WaitFor *WaitSpec `json:"wait_for,omitempty"` // block until a window is in front

	As          string `json:"as,omitempty"`           // store this step's output as {{name}}
	IgnoreError bool   `json:"ignore_error,omitempty"` // carry on if this step fails
}

// WaitSpec replaces fixed sleeps in cross-app macros: wait until the front
// app and window title match, then carry on.
type WaitSpec struct {
	App     string `json:"app,omitempty"`     // bundle id, or a regex on it
	Title   string `json:"title,omitempty"`   // regex on the window title
	Timeout int    `json:"timeout,omitempty"` // ms, default 5000
}

// AIProvider is either a command that takes the prompt (claude -p, ollama run)
// or an OpenAI-compatible chat completions endpoint.
type AIProvider struct {
	Cmd   []string `json:"cmd,omitempty"`
	Stdin bool     `json:"stdin,omitempty"` // feed the prompt on stdin instead of as the last argument
	URL   string   `json:"url,omitempty"`
	Model string   `json:"model,omitempty"`
	Key   string   `json:"key,omitempty"` // usually "{{secret.OPENAI_API_KEY}}"
}

type AIConfig struct {
	Default   string                 `json:"default,omitempty"`
	Providers map[string]*AIProvider `json:"providers,omitempty"`
}

// Trigger runs a macro without a tap.
//
//	{ "on": "every",  "every": 1800, "do": [...] }                  every N seconds
//	{ "on": "layout", "name": "Ableton", "do": [...] }              when focus brings that layout up
//	{ "on": "value",  "name": "build-status", "matches": "fail", "do": [...] }
//	                                                                when a pushed value starts matching
//	{ "on": "unlock", "do": [...] }                                 when the Mac is unlocked or wakes
//	{ "on": "start",  "do": [...] }                                 when the daemon starts
type Trigger struct {
	On      string  `json:"on"`
	Every   float64 `json:"every,omitempty"`
	Name    string  `json:"name,omitempty"`
	Matches string  `json:"matches,omitempty"`
	Do      Steps   `json:"do"`
}

// eachStep visits every step, including the ones nested in if and repeat.
func eachStep(steps Steps, fn func(Step)) {
	for _, s := range steps {
		fn(s)
		eachStep(s.Then, fn)
		eachStep(s.Else, fn)
		eachStep(s.Steps, fn)
	}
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

// Live makes a key dynamic. A shell command or builtin is polled while the
// key's layout is on the pad; a push value is set from outside through the
// local API (`morphpad set name value`). One line of output lands in "sub"
// (or "label" with into), two lines become label and sub. States restyle the
// tile when their regex matches the whole output, first match wins.
type Live struct {
	Shell   string      `json:"shell,omitempty"`
	Builtin string      `json:"builtin,omitempty"` // clock
	Push    string      `json:"push,omitempty"`    // name of a pushed value
	Every   float64     `json:"every,omitempty"`   // seconds, default 5
	Into    string      `json:"into,omitempty"`    // sub (default) | label
	States  []LiveState `json:"states,omitempty"`
}

type LiveState struct {
	Match string `json:"match"`
	Label string `json:"label,omitempty"`
	Sub   string `json:"sub,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Tone  string `json:"tone,omitempty"`
	Color string `json:"color,omitempty"`
	re    *regexp.Regexp
}

type Key struct {
	Label   string `json:"label"`
	Sub     string `json:"sub,omitempty"`
	Tone    string `json:"tone,omitempty"`    // "", accent, warn, dim
	Icon    string `json:"icon,omitempty"`    // file name in icons/ without .png
	Color   string `json:"color,omitempty"`   // "#RRGGBB" tile fill, overrides tone
	Do      Steps  `json:"do"`                // tap
	Hold    Steps  `json:"hold,omitempty"`    // press and hold
	Confirm bool   `json:"confirm,omitempty"` // ask for a second tap first
	Live    *Live  `json:"live,omitempty"`
}

// NamedLayout is a layout that isn't tied to an app: a folder you reach with
// a goto step or from the menu.
type NamedLayout struct {
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	Keys []*Key `json:"keys"`
}

type Context struct {
	Title string   `json:"title,omitempty"` // regex against the window title
	URL   string   `json:"url,omitempty"`   // regex against the active tab's URL (browsers)
	Name  string   `json:"name,omitempty"`
	Keys  []*Key   `json:"keys"`
	Use   []string `json:"use,omitempty"` // folders whose keys are appended
	re    *regexp.Regexp
	ure   *regexp.Regexp
}

type App struct {
	Bundle   string    `json:"bundle,omitempty"`
	Bundles  []string  `json:"bundles,omitempty"` // several apps sharing one layout
	Name     string    `json:"name"`
	Icon     string    `json:"icon,omitempty"` // shown in the layout menu
	Keys     []*Key    `json:"keys"`
	Use      []string  `json:"use,omitempty"` // folders whose keys are appended, e.g. shared prompts
	Contexts []Context `json:"contexts,omitempty"`
}

// fileLayout is what a file in layouts/ holds: an app (bundle), a web app
// (url at the top level, matched in any browser), both at once for something
// that ships as a desktop app and a site, one window of an app (bundle plus
// title), or a folder (none of those).
type fileLayout struct {
	Default bool `json:"default,omitempty"` // this file is the fallback layout
	App
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
}

type Config struct {
	Port       string `json:"port"`  // auto, /dev/cu.xxx, or tcp:host:port
	Theme      string `json:"theme"` // dark | light
	Cols       int    `json:"cols"`  // keys per page = cols x rows
	Rows       int    `json:"rows"`
	PollMs     int    `json:"poll_ms"`
	Icons      string `json:"icons_dir"`   // relative to the config file
	LayoutsDir string `json:"layouts_dir"` // one file per app or folder
	API        string `json:"api"`         // local HTTP API, "off" to disable
	Dim        int    `json:"dim_after"`   // seconds without a touch before the pad dims, 0 = never
	Default    struct {
		Name string `json:"name"`
		Icon string `json:"icon,omitempty"`
		Keys []*Key `json:"keys"`
	} `json:"default"`
	Swipe      bool          `json:"swipe"`      // swipe to change page; keys then fire on release
	Brightness int           `json:"brightness"` // backlight, 10 to 255
	Triggers   []Trigger     `json:"triggers"`
	AI         AIConfig      `json:"ai"`
	Layouts    []NamedLayout `json:"layouts"`
	Apps       []App         `json:"apps"`
	dir        string
	path       string
	usesURL    bool
}

const maxKeys = 32 // per layout, across all its pages

// browsers we can ask for the active tab's URL, bundle id -> AppleScript name.
var browsers = map[string]string{
	"com.google.Chrome":                 "Google Chrome",
	"com.apple.Safari":                  "Safari",
	"com.brave.Browser":                 "Brave Browser",
	"com.microsoft.edgemac":             "Microsoft Edge",
	"company.thebrowser.Browser":        "Arc",
	"com.google.Chrome.canary":          "Google Chrome Canary",
	"com.apple.SafariTechnologyPreview": "Safari Technology Preview",
}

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

func decodeConfig(raw []byte) (*Config, error) {
	c := &Config{Port: "auto", Theme: "dark", Cols: 2, Rows: 2, PollMs: 200,
		Icons: "icons", LayoutsDir: "layouts", API: "127.0.0.1:7792"}
	if err := strict(stripJSONC(raw), c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

// ParseConfig handles a single self-contained config, with no layouts folder.
func ParseConfig(raw []byte) (*Config, error) {
	c, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	return c, c.finish()
}

// LoadConfig reads the main config and then every *.json in the layouts
// folder, in file name order. One file per app keeps each one small.
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	c.dir, c.path = filepath.Dir(path), path
	if !filepath.IsAbs(c.Icons) {
		c.Icons = filepath.Join(c.dir, c.Icons)
	}
	if !filepath.IsAbs(c.LayoutsDir) {
		c.LayoutsDir = filepath.Join(c.dir, c.LayoutsDir)
	}
	files, _ := filepath.Glob(filepath.Join(c.LayoutsDir, "*.json"))
	sort.Strings(files)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var fl fileLayout
		if err := strict(stripJSONC(raw), &fl); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
		if fl.Name == "" {
			fl.Name = strings.TrimSuffix(filepath.Base(f), ".json")
		}
		if fl.Default {
			c.Default.Name, c.Default.Icon, c.Default.Keys = fl.Name, fl.Icon, fl.Keys
			continue
		}
		native := fl.Bundle != "" || len(fl.Bundles) > 0
		var allBrowsers []string
		for b := range browsers {
			allBrowsers = append(allBrowsers, b)
		}
		sort.Strings(allBrowsers)
		switch {
		case fl.URL != "":
			// The site, in any browser. The whole file is one context.
			web := Context{URL: fl.URL, Keys: fl.Keys, Use: fl.Use}
			if !native {
				web.Title = fl.Title
			}
			c.Apps = append(c.Apps, App{Bundles: allBrowsers, Name: fl.Name, Icon: fl.Icon,
				Contexts: append([]Context{web}, fl.Contexts...)})
			if native {
				c.Apps = append(c.Apps, App{Bundle: fl.Bundle, Bundles: fl.Bundles, Name: fl.Name, Icon: fl.Icon, Keys: fl.Keys, Use: fl.Use})
			}
		case fl.Title != "":
			// One window of an app (or a page title in any browser).
			a := App{Bundle: fl.Bundle, Bundles: fl.Bundles, Name: fl.Name, Icon: fl.Icon}
			if !native {
				a.Bundles = allBrowsers
			}
			a.Contexts = append([]Context{{Title: fl.Title, Keys: fl.Keys, Use: fl.Use}}, fl.Contexts...)
			c.Apps = append(c.Apps, a)
		case native:
			c.Apps = append(c.Apps, fl.App)
		default:
			if len(fl.Contexts) > 0 {
				return nil, fmt.Errorf("%s: contexts need a bundle, url or title to hang off", filepath.Base(f))
			}
			c.Layouts = append(c.Layouts, NamedLayout{Name: fl.Name, Icon: fl.Icon, Keys: fl.Keys})
		}
	}
	return c, c.finish()
}

var (
	iconName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func ciRegex(pat string) (*regexp.Regexp, error) {
	if pat == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pat, "(?") {
		pat = "(?i)" + pat
	}
	return regexp.Compile(pat)
}

// finish fills defaults and validates everything, so a bad config is caught
// at load time with a message that says where.
func (c *Config) finish() error {
	if c.Cols < 1 || c.Rows < 1 || c.Cols*c.Rows > 16 {
		return fmt.Errorf("config: grid %dx%d not supported (max 16 keys per page)", c.Cols, c.Rows)
	}
	if c.Theme != "dark" && c.Theme != "light" {
		return fmt.Errorf("config: theme must be dark or light")
	}
	if c.PollMs < 50 {
		c.PollMs = 50
	}
	if c.Default.Name == "" {
		c.Default.Name = "Desktop"
	}
	if c.Brightness == 0 {
		c.Brightness = 200
	}
	if c.Brightness < 10 || c.Brightness > 255 {
		return fmt.Errorf("config: brightness goes from 10 to 255")
	}
	for i, t := range c.Triggers {
		where := fmt.Sprintf("config: triggers[%d]", i)
		switch t.On {
		case "every":
			if t.Every < 5 {
				return fmt.Errorf("%s: every needs at least 5 seconds", where)
			}
		case "layout", "value":
			if t.Name == "" {
				return fmt.Errorf("%s: on %q needs a name", where, t.On)
			}
		case "unlock", "start":
		default:
			return fmt.Errorf("%s: on must be every, layout, value, unlock or start", where)
		}
		if _, err := ciRegex(t.Matches); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if len(t.Do) == 0 {
			return fmt.Errorf("%s: nothing to do", where)
		}
		for _, st := range t.Do {
			if err := st.validate(); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		}
	}
	if c.AI.Providers == nil {
		c.AI.Providers = map[string]*AIProvider{}
	}
	if c.AI.Providers["claude"] == nil {
		c.AI.Providers["claude"] = &AIProvider{Cmd: []string{"claude", "-p"}}
	}
	if c.AI.Default == "" {
		c.AI.Default = "claude"
	}
	for name, p := range c.AI.Providers {
		if (len(p.Cmd) == 0) == (p.URL == "") {
			return fmt.Errorf("config: ai provider %q needs exactly one of cmd or url", name)
		}
	}
	if c.AI.Providers[c.AI.Default] == nil {
		return fmt.Errorf("config: ai default %q is not a provider", c.AI.Default)
	}
	if c.Default.Icon == "" {
		c.Default.Icon = "house"
	}
	if err := c.checkKeys("default", c.Default.Keys); err != nil {
		return err
	}
	for i := range c.Layouts {
		l := &c.Layouts[i]
		if l.Name == "" {
			return fmt.Errorf("config: layouts[%d] has no name", i)
		}
		if l.Icon == "" {
			l.Icon = "folder"
		}
		if err := c.checkKeys(l.Name, l.Keys); err != nil {
			return err
		}
	}
	// "use" pulls a folder's keys onto the end of a layout, so shared sets
	// (prompt snippets, say) are written once.
	expand := func(where string, keys []*Key, use []string) ([]*Key, error) {
		for _, name := range use {
			found := false
			for i := range c.Layouts {
				if strings.EqualFold(c.Layouts[i].Name, name) {
					keys = append(append([]*Key{}, keys...), c.Layouts[i].Keys...)
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("config: %s: use %q is not a folder", where, name)
			}
		}
		return keys, nil
	}
	for i := range c.Apps {
		a := &c.Apps[i]
		var err error
		if a.Keys, err = expand(a.Name, a.Keys, a.Use); err != nil {
			return err
		}
		for j := range a.Contexts {
			if a.Contexts[j].Keys, err = expand(a.Name, a.Contexts[j].Keys, a.Contexts[j].Use); err != nil {
				return err
			}
		}
	}
	for i := range c.Apps {
		a := &c.Apps[i]
		if a.Bundle == "" && len(a.Bundles) == 0 {
			return fmt.Errorf("config: apps[%d] (%s) has no bundle id", i, a.Name)
		}
		if a.Name == "" {
			a.Name = a.Bundle
		}
		if a.Icon == "" {
			a.Icon = "app-window"
		}
		if err := c.checkKeys(a.Name, a.Keys); err != nil {
			return err
		}
		for j := range a.Contexts {
			x := &a.Contexts[j]
			where := a.Name
			if x.Name != "" {
				where += " / " + x.Name
			}
			if x.Title == "" && x.URL == "" {
				return fmt.Errorf("config: %s: a context needs a title or url pattern", where)
			}
			var err error
			if x.re, err = ciRegex(x.Title); err != nil {
				return fmt.Errorf("config: %s: title: %w", where, err)
			}
			if x.ure, err = ciRegex(x.URL); err != nil {
				return fmt.Errorf("config: %s: url: %w", where, err)
			}
			if x.URL != "" {
				c.usesURL = true
			}
			if err := c.checkKeys(where, x.Keys); err != nil {
				return err
			}
		}
	}
	// goto targets can only be checked once every layout name is known.
	names := map[string]bool{"auto": true}
	for _, r := range c.All() {
		names[strings.ToLower(r.Name)] = true
	}
	for _, r := range c.All() {
		for _, k := range r.Keys {
			if k == nil {
				continue
			}
			var bad error
			eachStep(append(append(Steps{}, k.Do...), k.Hold...), func(st Step) {
				// A goto built from a variable can only be checked when it runs.
				if st.Goto != "" && !strings.Contains(st.Goto, "{{") && !names[strings.ToLower(st.Goto)] {
					bad = fmt.Errorf("config: %s key %q: goto %q is not a layout name", r.Name, k.Label, st.Goto)
				}
				if st.AI != "" && st.With != "" && c.AI.Providers[st.With] == nil {
					bad = fmt.Errorf("config: %s key %q: ai provider %q is not in the config", r.Name, k.Label, st.With)
				}
			})
			if bad != nil {
				return bad
			}
		}
	}
	return nil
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
		for _, s := range append(append(Steps{}, k.Do...), k.Hold...) {
			if err := s.validate(); err != nil {
				return fmt.Errorf("config: %s key %d (%s): %w", where, i, k.Label, err)
			}
		}
		if err := k.Live.validate(); err != nil {
			return fmt.Errorf("config: %s key %d (%s): live: %w", where, i, k.Label, err)
		}
	}
	return nil
}

func (a *App) matches(bundle string) bool {
	if a.Bundle == bundle {
		return bundle != ""
	}
	for _, b := range a.Bundles {
		if b == bundle {
			return true
		}
	}
	return false
}

func (a *App) contextName(x *Context) string {
	if x.Name == "" {
		return a.Name
	}
	return a.Name + " / " + x.Name
}

// Resolve picks the layout for the focused app, window title and (in a
// browser) tab URL. Any matching context wins over an app's base layout, so
// several files can hang contexts off the same app. Then the default.
func (c *Config) Resolve(bundle, title, url string) Resolved {
	for i := range c.Apps {
		a := &c.Apps[i]
		if !a.matches(bundle) {
			continue
		}
		for j := range a.Contexts {
			x := &a.Contexts[j]
			if (x.re == nil || x.re.MatchString(title)) && (x.ure == nil || x.ure.MatchString(url)) {
				return Resolved{Sig: fmt.Sprintf("a%d/c%d", i, j), Name: a.contextName(x), Icon: a.Icon, Keys: x.Keys}
			}
		}
	}
	for i := range c.Apps {
		a := &c.Apps[i]
		if a.matches(bundle) && len(a.Keys) > 0 {
			return Resolved{Sig: fmt.Sprintf("a%d", i), Name: a.Name, Icon: a.Icon, Keys: a.Keys}
		}
	}
	return Resolved{Sig: "default", Name: c.Default.Name, Icon: c.Default.Icon, Keys: c.Default.Keys}
}

// All lists every layout in the config, in menu order. A layout that exists
// as both a desktop app and a site shows up once.
func (c *Config) All() []Resolved {
	all := c.all()
	seen := map[string]bool{}
	out := all[:0]
	for _, r := range all {
		if !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r)
		}
	}
	return out
}

func (c *Config) all() []Resolved {
	out := []Resolved{{Sig: "default", Name: c.Default.Name, Icon: c.Default.Icon, Keys: c.Default.Keys}}
	for i := range c.Layouts {
		l := &c.Layouts[i]
		out = append(out, Resolved{Sig: fmt.Sprintf("l%d", i), Name: l.Name, Icon: l.Icon, Keys: l.Keys})
	}
	for i := range c.Apps {
		a := &c.Apps[i]
		if len(a.Keys) > 0 {
			out = append(out, Resolved{Sig: fmt.Sprintf("a%d", i), Name: a.Name, Icon: a.Icon, Keys: a.Keys})
		}
		for j := range a.Contexts {
			x := &a.Contexts[j]
			out = append(out, Resolved{Sig: fmt.Sprintf("a%d/c%d", i, j), Name: a.contextName(x), Icon: a.Icon, Keys: x.Keys})
		}
	}
	return out
}

func (l *Live) validate() error {
	if l == nil {
		return nil
	}
	n := 0
	for _, set := range []bool{l.Shell != "", l.Builtin != "", l.Push != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("needs exactly one of shell, builtin or push")
	}
	if l.Builtin != "" && l.Builtin != "clock" {
		return fmt.Errorf("unknown builtin %q", l.Builtin)
	}
	if l.Push != "" && !iconName.MatchString(l.Push) {
		return fmt.Errorf("push name %q should be a plain name like build-status", l.Push)
	}
	if l.Into != "" && l.Into != "sub" && l.Into != "label" {
		return fmt.Errorf("into must be sub or label")
	}
	if l.Every == 0 {
		l.Every = 5
	}
	if l.Every < 0.5 {
		l.Every = 0.5
	}
	for i := range l.States {
		st := &l.States[i]
		pat := st.Match
		if !strings.HasPrefix(pat, "(?") {
			pat = "(?im)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return err
		}
		st.re = re
		switch st.Tone {
		case "", "accent", "warn", "dim":
		default:
			return fmt.Errorf("unknown tone %q", st.Tone)
		}
		if st.Icon != "" && !iconName.MatchString(st.Icon) {
			return fmt.Errorf("bad icon name %q", st.Icon)
		}
		if st.Color != "" && !hexColor.MatchString(st.Color) {
			return fmt.Errorf("bad color %q", st.Color)
		}
	}
	return nil
}
