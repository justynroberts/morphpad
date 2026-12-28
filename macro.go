package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// The macro engine. A macro is a list of steps run in order on the Mac.
//
// Variables are written {{name}} and work in any text field:
//
//	{{clipboard}}  {{selection}}   what's copied / what's selected in the front app
//	{{app}} {{bundle}} {{title}} {{url}}   the front app, window and browser tab
//	{{date}} {{time}}
//	{{last}}                       output of the previous step that produced any
//	{{env.NAME}}                   environment variable
//	{{secret.NAME}}                from the macOS Keychain (morphpad secret set NAME)
//	{{live.name}}                  a value pushed with `morphpad set name ...`
//	{{anything}}                   whatever an earlier step stored with "as": "anything"
//
// In shell steps a variable becomes a quoted environment reference, so text
// with quotes or semicolons in it can't break out into the command line.

var errStopped = errors.New("stopped")

var varRef = regexp.MustCompile(`\{\{\s*([a-zA-Z][a-zA-Z0-9_.-]*)\s*\}\}`)

type macroRun struct {
	ctx     context.Context
	r       *Runner
	ui      macroUI
	vars    map[string]string
	start   time.Time
	touched bool // the tile's hint was changed, so it needs putting back
}

func (r *Runner) runJob(j job) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &macroRun{ctx: ctx, r: r, ui: j.ui, vars: map[string]string{}, start: time.Now()}
	for k, v := range j.vars {
		m.vars[k] = v
	}
	r.mu.Lock()
	r.curTag, r.curCancel, r.curStart = j.tag, cancel, m.start
	r.mu.Unlock()
	err := m.runSteps(j.steps, true)
	r.mu.Lock()
	r.curCancel = nil
	r.mu.Unlock()
	if ctx.Err() != nil {
		log.Printf("macro cancelled")
		err = nil
	}
	if errors.Is(err, errStopped) {
		err = nil
	}
	if err != nil {
		log.Printf("macro failed: %v", err)
	}
	if j.ui.done != nil {
		j.ui.done(err, m.touched)
	}
}

// slow steps get their progress shown at once; quick ones only if the macro
// has already been running long enough to notice.
var slowKinds = map[string]string{"ai": "thinking", "wait_for": "waiting", "ask": "asking"}

func (m *macroRun) runSteps(steps Steps, top bool) error {
	for i, s := range steps {
		if top && m.ui.progress != nil && !m.r.dryRun {
			what, slow := slowKinds[s.kind()]
			if slow || time.Since(m.start) > 400*time.Millisecond {
				if !slow {
					what = s.kind()
				}
				text := what
				if len(steps) > 1 {
					text = fmt.Sprintf("%d/%d %s", i+1, len(steps), what)
				}
				m.ui.progress(text)
				m.touched = true
			}
		}
		err := m.step(s)
		if err != nil && s.IgnoreError && !errors.Is(err, errStopped) {
			log.Printf("macro: %s step failed, carrying on: %v", s.kind(), err)
			err = nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

const (
	modeRaw = iota
	modeShell
	modeAppleScript
)

// lookup resolves a variable. Built-ins are fetched on first use and then
// held for the rest of the macro, so {{selection}} is one copy, not several.
func (m *macroRun) lookup(name string) (string, error) {
	if v, ok := m.vars[name]; ok {
		return v, nil
	}
	var v string
	switch {
	case name == "last":
		return "", nil
	case name == "clipboard":
		v = clipGet()
	case name == "selection":
		v = selectedText()
	case name == "date":
		v = time.Now().Format("2006-01-02")
	case name == "time":
		v = time.Now().Format("15:04")
	case name == "app" || name == "bundle" || name == "title" || name == "url":
		var f Focus
		if m.r.Focus != nil {
			f = m.r.Focus()
		}
		_, _, appName, _ := frontApp()
		if appName == "" {
			appName = f.Bundle
		}
		m.vars["app"], m.vars["bundle"], m.vars["title"], m.vars["url"] = appName, f.Bundle, f.Title, f.URL
		return m.vars[name], nil
	case strings.HasPrefix(name, "env."):
		return os.Getenv(strings.TrimPrefix(name, "env.")), nil
	case strings.HasPrefix(name, "secret."):
		s, err := secretGet(strings.TrimPrefix(name, "secret."))
		if err != nil {
			return "", fmt.Errorf("{{%s}}: %w", name, err)
		}
		v = s
	case strings.HasPrefix(name, "live."):
		if m.r.Live != nil {
			return m.r.Live(strings.TrimPrefix(name, "live.")), nil
		}
		return "", nil
	default:
		return "", fmt.Errorf("unknown variable {{%s}}", name)
	}
	m.vars[name] = v
	return v, nil
}

// expand substitutes variables. env collects what a shell step needs exported.
func (m *macroRun) expand(s string, mode int, env *[]string) (string, error) {
	var firstErr error
	out := varRef.ReplaceAllStringFunc(s, func(ref string) string {
		name := varRef.FindStringSubmatch(ref)[1]
		v, err := m.lookup(name)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return ""
		}
		switch mode {
		case modeShell:
			key := "MP_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(name))
			*env = append(*env, key+"="+v)
			return `"$` + key + `"`
		case modeAppleScript:
			return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v)
		}
		return v
	})
	return out, firstErr
}

func (m *macroRun) step(s Step) error {
	r := m.r
	if err := m.ctx.Err(); err != nil {
		return err
	}
	if r.dryRun {
		log.Printf("dry-run: %s", s.kind())
		return nil
	}
	raw := func(t string) (string, error) { return m.expand(t, modeRaw, nil) }
	out, produced := "", false
	var err error

	switch s.kind() {
	case "keys":
		var combo string
		if combo, err = raw(s.Keys); err != nil {
			return err
		}
		code, flags, perr := parseCombo(combo)
		if perr != nil {
			return perr
		}
		postKey(code, flags)
		time.Sleep(15 * time.Millisecond)
	case "type":
		var t string
		if t, err = raw(s.Type); err != nil {
			return err
		}
		// In chunks, so a long paste-by-typing can be cancelled part way.
		runes := []rune(t)
		for len(runes) > 0 && m.ctx.Err() == nil {
			n := min(len(runes), 24)
			typeText(string(runes[:n]))
			runes = runes[n:]
		}
	case "wait":
		select {
		case <-time.After(time.Duration(s.Wait) * time.Millisecond):
		case <-m.ctx.Done():
		}
	case "shell":
		var env []string
		var cmd string
		if cmd, err = m.expand(s.Shell, modeShell, &env); err != nil {
			return err
		}
		c := m.cmd(userShell(), "-lc", cmd)
		c.Dir = r.dir
		c.Env = append(append(os.Environ(), "PATH="+toolPath()), env...)
		out, err = runOut(c)
		produced = true
	case "applescript":
		var script string
		if script, err = m.expand(s.AppleScript, modeAppleScript, nil); err != nil {
			return err
		}
		out, err = runOut(m.cmd("osascript", "-e", script))
		produced = true
	case "shortcut":
		_, err = runOut(m.cmd("shortcuts", "run", s.Shortcut))
	case "open":
		var app string
		if app, err = raw(s.Open); err != nil {
			return err
		}
		_, err = runOut(m.cmd("open", "-a", app))
	case "url":
		var u string
		if u, err = raw(s.URL); err != nil {
			return err
		}
		_, err = runOut(m.cmd("open", u))
	case "goto":
		var name string
		if name, err = raw(s.Goto); err != nil {
			return err
		}
		if r.Goto != nil {
			r.Goto(name)
		}
	case "copy":
		var t string
		if t, err = raw(s.Copy); err != nil {
			return err
		}
		clipSet(t)
	case "paste":
		var t string
		if t, err = raw(s.Paste); err != nil {
			return err
		}
		// Pasting is instant and survives any keyboard layout, unlike typing a
		// long answer key by key. The old clipboard goes back afterwards.
		old := clipGet()
		clipSet(t)
		time.Sleep(60 * time.Millisecond)
		postKey(keyCodes["v"], flagCmd)
		time.Sleep(400 * time.Millisecond)
		clipSet(old)
	case "notify":
		var t string
		if t, err = m.expand(s.Notify, modeAppleScript, nil); err != nil {
			return err
		}
		_, err = runOut(m.cmd("osascript", "-e", `display notification "`+t+`" with title "morphpad"`))
	case "stop":
		log.Printf("macro: stop: %s", s.Stop)
		return errStopped
	case "ai":
		var prompt, system string
		if prompt, err = raw(s.AI); err != nil {
			return err
		}
		if system, err = raw(s.System); err != nil {
			return err
		}
		out, err = m.ai(s.With, s.Model, system, prompt)
		produced = true
	case "ask":
		var title string
		if title, err = raw(s.Ask); err != nil {
			return err
		}
		if r.Ask == nil {
			return fmt.Errorf("ask: no pad to ask on")
		}
		pick, ok := r.Ask(m.ctx, title, s.Choices)
		if !ok {
			log.Printf("macro: %q cancelled on the pad", title)
			return errStopped
		}
		out, produced = pick, true
	case "if":
		var v string
		if v, err = raw(s.If); err != nil {
			return err
		}
		yes := false
		if s.Matches != "" {
			re, _ := ciRegex(s.Matches)
			yes = re.MatchString(v)
		} else {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "", "false", "0", "no", "off":
			default:
				yes = true
			}
		}
		if yes {
			return m.runSteps(s.Then, false)
		}
		return m.runSteps(s.Else, false)
	case "repeat":
		for i := 0; i < s.Repeat; i++ {
			if err := m.runSteps(s.Steps, false); err != nil {
				return err
			}
		}
	case "wait_for":
		err = m.waitFor(s.WaitFor)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", s.kind(), err)
	}
	if produced {
		m.vars["last"] = out
		if s.As != "" {
			m.vars[s.As] = out
		}
	}
	return nil
}

// cmd builds a command that dies with the macro if it's cancelled.
func (m *macroRun) cmd(name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(m.ctx, name, args...)
	c.WaitDelay = time.Second
	return c
}

func (m *macroRun) waitFor(w *WaitSpec) error {
	app, _ := ciRegex(w.App)
	title, _ := ciRegex(w.Title)
	timeout := time.Duration(w.Timeout) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		if m.r.Focus != nil {
			f := m.r.Focus()
			if (app == nil || app.MatchString(f.Bundle)) && (title == nil || title.MatchString(f.Title)) {
				return nil
			}
		}
		if err := m.ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("nothing matching app %q title %q came to the front in %s", w.App, w.Title, timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ai sends a prompt to a provider and returns the answer.
func (m *macroRun) ai(with, model, system, prompt string) (string, error) {
	if m.r.AI == nil {
		return "", fmt.Errorf("no ai providers configured")
	}
	conf := m.r.AI()
	if with == "" {
		with = conf.Default
	}
	p := conf.Providers[with]
	if p == nil {
		return "", fmt.Errorf("unknown provider %q", with)
	}
	ctx, cancel := context.WithTimeout(m.ctx, 3*time.Minute)
	defer cancel()

	if len(p.Cmd) > 0 {
		if system != "" {
			prompt = system + "\n\n" + prompt
		}
		args := append([]string{}, p.Cmd[1:]...)
		if !p.Stdin {
			args = append(args, prompt)
		}
		c := exec.CommandContext(ctx, p.Cmd[0], args...)
		c.WaitDelay = time.Second
		c.Env = append(os.Environ(), "PATH="+toolPath())
		c.Dir = m.r.dir
		if p.Stdin {
			c.Stdin = strings.NewReader(prompt)
		}
		return runOut(c)
	}

	if model == "" {
		model = p.Model
	}
	if model == "" {
		return "", fmt.Errorf("provider %q has no model set", with)
	}
	key, err := m.expand(p.Key, modeRaw, nil)
	if err != nil {
		return "", err
	}
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var msgs []msg
	if system != "" {
		msgs = append(msgs, msg{"system", system})
	}
	msgs = append(msgs, msg{"user", prompt})
	body, _ := json.Marshal(map[string]any{"model": model, "messages": msgs})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw[:min(len(raw), 300)])))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", fmt.Errorf("couldn't read the provider's reply")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

// toolPath is PATH with the usual homes of developer tools in front. A
// launchd agent starts with a bare PATH that has none of them.
func toolPath() string {
	home, _ := os.UserHomeDir()
	return home + "/.local/bin:" + home + "/.claude/local:/opt/homebrew/bin:/usr/local/bin:" + os.Getenv("PATH")
}

// runOut runs a command and returns its trimmed stdout. A non-zero exit is an
// error that carries the tail of stderr, which is usually the useful part.
func runOut(c *exec.Cmd) (string, error) {
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err := c.Run()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 200 {
			tail = tail[len(tail)-200:]
		}
		return out, fmt.Errorf("%v: %s", err, tail)
	}
	return out, nil
}

// Secrets live in the macOS Keychain under the service name "morphpad", never
// in the config. An environment variable of the same name wins if it's set.
func secretGet(name string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	out, err := exec.Command("security", "find-generic-password", "-s", "morphpad", "-a", name, "-w").Output()
	if err != nil {
		return "", fmt.Errorf("no secret called %s (store it with: morphpad secret set %s)", name, name)
	}
	return strings.TrimSpace(string(out)), nil
}
