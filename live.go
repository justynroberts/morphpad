package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// liveEngine polls the commands behind dynamic keys. Results are cached per
// command, so the same command on two keys runs once, and a layout coming
// back on screen shows its last values straight away.
type liveEngine struct {
	mu       sync.Mutex
	vals     map[string]string
	last     map[string]time.Time
	running  map[string]bool
	dir      string
	onChange func(id string)
}

func newLiveEngine(dir string) *liveEngine {
	return &liveEngine{vals: map[string]string{}, last: map[string]time.Time{}, running: map[string]bool{}, dir: dir}
}

func liveID(l *Live) string {
	if l.Builtin != "" {
		return "bi:" + l.Builtin
	}
	if l.Push != "" {
		return "push:" + l.Push
	}
	return "sh:" + l.Shell
}

func (e *liveEngine) value(l *Live) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.vals[liveID(l)]
}

// set stores a value pushed from outside (the local API).
func (e *liveEngine) set(name, v string) {
	id := "push:" + name
	e.mu.Lock()
	old, seen := e.vals[id]
	e.vals[id] = v
	e.mu.Unlock()
	if (!seen || old != v) && e.onChange != nil {
		e.onChange(id)
	}
}

// snapshot copies the current values, for the API's /state.
func (e *liveEngine) snapshot() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]string, len(e.vals))
	for k, v := range e.vals {
		out[k] = v
	}
	return out
}

// kick makes everything on screen refresh on the next tick. Called after a
// key press so a toggle shows its new state without waiting for its interval.
func (e *liveEngine) kick() {
	e.mu.Lock()
	e.last = map[string]time.Time{}
	e.mu.Unlock()
}

// tick is called a few times a second with the keys currently on the pad.
// Only those get polled; nothing runs for layouts that aren't showing.
func (e *liveEngine) tick(keys []*Key) {
	now := time.Now()
	for _, k := range keys {
		if k == nil || k.Live == nil || k.Live.Push != "" {
			continue // pushed values arrive on their own, nothing to poll
		}
		l, id := k.Live, liveID(k.Live)
		e.mu.Lock()
		due := !e.running[id] && now.Sub(e.last[id]) >= time.Duration(l.Every*float64(time.Second))
		if due {
			e.running[id] = true
		}
		e.mu.Unlock()
		if !due {
			continue
		}
		go func() {
			v := e.run(l)
			e.mu.Lock()
			old, seen := e.vals[id]
			e.vals[id] = v
			e.last[id] = time.Now()
			e.running[id] = false
			e.mu.Unlock()
			if (!seen || old != v) && e.onChange != nil {
				e.onChange(id)
			}
		}()
	}
}

func (e *liveEngine) run(l *Live) string {
	if l.Builtin == "clock" {
		t := time.Now()
		return t.Format("15:04") + "\n" + t.Format("Mon 2 Jan")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/sh", "-c", l.Shell)
	c.Dir = e.dir
	// A launchd agent gets a bare PATH; Homebrew tools (docker, git, gh) live here.
	c.Env = append(os.Environ(), "PATH=/opt/homebrew/bin:/usr/local/bin:"+os.Getenv("PATH"))
	c.WaitDelay = 500 * time.Millisecond // don't hang on a child that kept our pipe
	out, _ := c.Output()
	return strings.TrimSpace(string(out))
}

// renderKey applies a live value and its matching state to a copy of the key.
func renderKey(k *Key, e *liveEngine) Key {
	out := *k
	if k.Live == nil {
		return out
	}
	v := e.value(k.Live)
	if v == "" {
		return out
	}
	lines := strings.Split(v, "\n")
	switch {
	case len(lines) >= 2:
		out.Label, out.Sub = lines[0], lines[1]
	case k.Live.Into == "label":
		out.Label = lines[0]
	default:
		out.Sub = lines[0]
	}
	for i := range k.Live.States {
		st := &k.Live.States[i]
		if !st.re.MatchString(v) {
			continue
		}
		if st.Label != "" {
			out.Label = st.Label
		}
		if st.Sub != "" {
			out.Sub = st.Sub
		}
		if st.Icon != "" {
			out.Icon = st.Icon
		}
		if st.Tone != "" {
			out.Tone, out.Color = st.Tone, ""
		}
		if st.Color != "" {
			out.Color = st.Color
		}
		break
	}
	return out
}

var folds = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ñ", "n", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ý", "y", "ß", "ss", "æ", "ae", "œ", "oe",
	"Á", "A", "À", "A", "Â", "A", "Ä", "A", "Å", "A", "Ç", "C", "É", "E", "È", "E", "Ê", "E", "Ñ", "N",
	"Ó", "O", "Ö", "O", "Ø", "O", "Ú", "U", "Ü", "U",
	"‘", "'", "’", "'", "“", "\"", "”", "\"", "–", "-", "—", "-", "…", "...", "×", "x", "£", "GBP", "€", "EUR",
)

// padText makes a string safe for the pad: its fonts are 7-bit ASCII and each
// field holds 19 characters. Accents fold, anything else unprintable drops.
func padText(s string) string { return padTextN(s, 19) }

func padTextN(s string, max int) string {
	s = folds.Replace(strings.TrimSpace(s))
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r < 32 || r > 126 {
			continue
		}
		if n == max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}
