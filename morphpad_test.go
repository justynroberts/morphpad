package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCombo(t *testing.T) {
	c, f, err := parseCombo("Cmd+Shift+K")
	if err != nil || c != 40 || f != flagCmd|flagShift {
		t.Fatalf("got %d %#x %v", c, f, err)
	}
	if _, _, err := parseCombo("cmd+bogus"); err == nil {
		t.Fatal("want error for unknown key")
	}
	if _, _, err := parseCombo("cmd+shift"); err == nil {
		t.Fatal("want error for modifier only")
	}
}

func TestJSONC(t *testing.T) {
	in := `{ // comment
	  "port": "tcp:1//2", /* block */ "cols": 2, "rows": 1,
	  "default": {"keys": [ {"label":"a","do":{"keys":"cmd+k"}}, ]},
	}`
	c, err := ParseConfig([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "tcp:1//2" || len(c.Default.Keys) != 1 {
		t.Fatalf("bad parse: %+v", c)
	}
}

func TestShippedConfig(t *testing.T) {
	c, err := LoadConfig("morphpad.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ bundle, title, want string }{
		{"com.apple.Terminal", "justyn — -zsh — 80×24", "Terminal"},
		{"com.apple.Terminal", "justyn — vim main.go — 80×24", "Terminal / vim"},
		{"com.apple.Terminal", "justyn — nvim — 80×24", "Terminal / vim"},
		{"com.apple.Terminal", "justyn — ssh root@box — 80×24", "Terminal / ssh"},
		{"com.apple.Terminal", "environment — -zsh — 80×24", "Terminal"},
		{"com.apple.Safari", "whatever", "Desktop"},
	}
	for _, tc := range cases {
		if got := c.Resolve(tc.bundle, tc.title, "").Name; got != tc.want {
			t.Errorf("%s %q: got %q want %q", tc.bundle, tc.title, got, tc.want)
		}
	}
}

func TestBadConfig(t *testing.T) {
	for _, in := range []string{
		`{"default":{"keys":[{"label":"x","do":{"keys":"cmd+k","type":"x"}}]}}`,
		`{"default":{"keys":[{"label":"x","do":{"kees":"cmd+k"}}]}}`,
		`{"apps":[{"bundle":"a","contexts":[{"title":"(","name":"x"}]}]}`,
	} {
		if _, err := ParseConfig([]byte(in)); err == nil {
			t.Errorf("want error for %s", in)
		}
	}
}

func TestAll(t *testing.T) {
	c, err := LoadConfig("morphpad.json")
	if err != nil {
		t.Fatal(err)
	}
	all := c.All()
	var names []string
	for _, r := range all {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "Desktop,AI,Prompts,System,Ableton,ChatGPT,Claude Code,Claude,Terminal,Terminal / vim,Terminal / ssh" {
		t.Fatalf("menu order: %s", got)
	}
	for _, tc := range []struct{ bundle, title, url, want string }{
		{"com.anthropic.claudefordesktop", "Claude", "", "Claude"},
		{"com.google.Chrome", "x", "https://claude.ai/chat/1", "Claude"},
		{"com.apple.Safari", "x", "https://chatgpt.com/", "ChatGPT"},
		{"com.apple.Terminal", "justyn — claude — 80×24", "", "Claude Code"},
		{"com.apple.Terminal", "justyn — vim — 80×24", "", "Terminal / vim"},
		{"com.google.Chrome", "x", "https://news.bbc.co.uk", "Desktop"},
	} {
		if got := c.Resolve(tc.bundle, tc.title, tc.url).Name; got != tc.want {
			t.Errorf("%s %q %s: got %q want %q", tc.bundle, tc.title, tc.url, got, tc.want)
		}
	}
	if n := len(c.Resolve("com.anthropic.claudefordesktop", "", "").Keys); n != 12 {
		t.Errorf("Claude should be its 4 keys plus the 8 shared prompts, got %d", n)
	}
	if false {
		t.Fatalf("unexpected menu: %+v", all)
	}
	if c.Cols*c.Rows != 4 {
		t.Fatalf("shipped config should be four keys per page")
	}
}

func TestIcons(t *testing.T) {
	c, err := LoadConfig("morphpad.json")
	if err != nil {
		t.Fatal(err)
	}
	st := newIconStore("icons")
	check := func(keys []*Key) {
		for _, k := range keys {
			if k == nil {
				continue
			}
			if k.Icon == "" {
				t.Errorf("key %q has no icon", k.Label)
			} else if st.message(k.Icon, 40) == nil {
				t.Errorf("key %q: icon %q missing from icons/", k.Label, k.Icon)
			}
			if k.Live != nil {
				for _, ls := range k.Live.States {
					if ls.Icon != "" && st.message(ls.Icon, 40) == nil {
						t.Errorf("key %q: state icon %q missing from icons/", k.Label, ls.Icon)
					}
				}
			}
		}
	}
	for _, r := range c.All() {
		check(r.Keys)
		if st.message(r.Icon, 40) == nil {
			t.Errorf("layout %q: menu icon %q missing", r.Name, r.Icon)
		}
	}
	if st.message("crosshair", 40) == nil {
		t.Error("crosshair icon missing")
	}
}

func TestLiveRender(t *testing.T) {
	c, err := ParseConfig([]byte(`{"default":{"keys":[
	  {"label":"sound","icon":"a","do":{"keys":"f1"},"live":{"shell":"x","states":[
	    {"match":"true","label":"muted","icon":"b","tone":"warn"},
	    {"match":"false","sub":"on","color":"#00FF00"}]}},
	  {"label":"git","live":{"shell":"y"}},
	  {"label":"n","live":{"shell":"z","into":"label"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	e := newLiveEngine(".")
	k := c.Default.Keys
	if got := renderKey(k[0], e); got.Label != "sound" || got.Icon != "a" {
		t.Errorf("no value yet should render the base key, got %+v", got)
	}
	e.vals["sh:x"] = "true"
	if got := renderKey(k[0], e); got.Label != "muted" || got.Icon != "b" || got.Tone != "warn" || got.Sub != "true" {
		t.Errorf("true state: %+v", got)
	}
	e.vals["sh:x"] = "false"
	if got := renderKey(k[0], e); got.Label != "sound" || got.Sub != "on" || got.Color != "#00FF00" {
		t.Errorf("false state: %+v", got)
	}
	e.vals["sh:y"] = "main\n3 changed\ndirty"
	if got := renderKey(k[1], e); got.Label != "main" || got.Sub != "3 changed" {
		t.Errorf("two lines: %+v", got)
	}
	e.vals["sh:z"] = "42"
	if got := renderKey(k[2], e); got.Label != "42" {
		t.Errorf("into label: %+v", got)
	}
	if got := padText("  Beyoncé – “Déjà Vu” (Live at Wembley) 日本 "); got != "Beyonce - \"Deja Vu\"" {
		t.Errorf("padText: %q", got)
	}
}

func TestGotoValidation(t *testing.T) {
	bad := `{"default":{"keys":[{"label":"x","do":{"goto":"Nowhere"}}]}}`
	if _, err := ParseConfig([]byte(bad)); err == nil {
		t.Error("want error for goto to a missing layout")
	}
	ok := `{"default":{"keys":[{"label":"x","do":{"goto":"sys"}}]},"layouts":[{"name":"Sys","keys":[{"label":"b","do":{"goto":"auto"}}]}]}`
	if _, err := ParseConfig([]byte(ok)); err != nil {
		t.Error(err)
	}
}

func TestLearn(t *testing.T) {
	// cmd+shift+k, then a plain letter (ignored), then F9 on its own.
	if c, ok := comboFromEvent(40, flagCmd|flagShift|1<<8); !ok || c != "cmd+shift+k" {
		t.Errorf("combo: %q %v", c, ok)
	}
	if _, ok := comboFromEvent(40, 0); ok {
		t.Error("plain typing should be ignored")
	}
	if c, ok := comboFromEvent(101, 0); !ok || c != "f9" {
		t.Errorf("f9: %q %v", c, ok)
	}
	blob := "Apple\tQ\t-1\t0\nFile > New Tab\tT\t-1\t0\nFile > Close Window\tW\t-1\t1\n" +
		"View > Enter Full Screen\tF\t-1\t4\nEdit > Delete Line\t\t51\t0\nFile > Dup\tT\t-1\t0\nMyApp > Services > X\tX\t-1\t0\n"
	items := parseMenus(blob)
	want := []string{"New Tab=cmd+t", "Close Window=cmd+shift+w", "Enter Full Screen=ctrl+cmd+f", "Delete Line=cmd+backspace"}
	if len(items) != len(want) {
		t.Fatalf("menus: %+v", items)
	}
	for i, w := range want {
		if got := items[i].Title + "=" + items[i].Combo; got != w {
			t.Errorf("menu %d: got %s want %s", i, got, w)
		}
	}
	k := keyFor("Delete Line…", "cmd+backspace")
	if k.Label != "delete line" || k.Icon != "trash" || !k.Confirm || k.Tone != "warn" {
		t.Errorf("keyFor: %+v", k)
	}

	// Learned keys land in a layout file the loader accepts, and re-learning doesn't duplicate.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "c.json"), []byte(`{}`), 0o644)
	file := filepath.Join(dir, "layouts", "my-app.json")
	keys := []*Key{keyFor("New Tab", "cmd+t"), keyFor("Save", "cmd+s")}
	if n, err := mergeLayoutFile(file, "com.me.app", "My App", keys); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if n, _ := mergeLayoutFile(file, "com.me.app", "My App", append(keys, keyFor("Find", "cmd+f"))); n != 1 {
		t.Errorf("second merge added %d, want 1", n)
	}
	c, err := LoadConfig(filepath.Join(dir, "c.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := c.Resolve("com.me.app", "", "")
	if r.Name != "My App" || len(r.Keys) != 3 || r.Keys[1].Do[0].Keys != "cmd+s" {
		t.Errorf("learned layout: %+v", r)
	}
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), `"do": {`) {
		t.Error("single steps should be written as objects")
	}
}

func TestWebAppAndScaffold(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "layouts"), 0o755)
	os.WriteFile(filepath.Join(dir, "c.json"), []byte(`{}`), 0o644)
	// A web app file: url at the top level, matched in any browser.
	os.WriteFile(filepath.Join(dir, "layouts", "pane.json"), []byte(`{ "url": "localhost:5173", "name": "Pane",
	  "keys": [ {"label":"reload","do":{"keys":"cmd+r"},"hold":{"keys":"cmd+shift+r"}} ] }`), 0o644)
	// A scaffold as written by `morphpad new`, comments and all.
	os.WriteFile(filepath.Join(dir, "layouts", "tool.json"),
		[]byte(strings.NewReplacer("%[1]s", "Tool", "%[2]s", "  \"bundle\": \"com.me.tool\",\n", "%[3]q", `"Tool"`, "%[4]s", "tool").Replace(scaffold)), 0o644)
	c, err := LoadConfig(filepath.Join(dir, "c.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.usesURL {
		t.Error("usesURL should be set")
	}
	if got := c.Resolve("com.google.Chrome", "x", "http://localhost:5173/servers").Name; got != "Pane" {
		t.Errorf("web app: %q", got)
	}
	if got := c.Resolve("com.google.Chrome", "x", "https://example.com").Name; got != "Desktop" {
		t.Errorf("other tab: %q", got)
	}
	if got := c.Resolve("com.me.tool", "", ""); got.Name != "Tool" || len(got.Keys) != 4 || !got.Keys[3].Confirm {
		t.Errorf("scaffold: %+v", got)
	}
	if w := toWire(c.Resolve("com.apple.Safari", "", "localhost:5173").Keys[0], nil); !w.H {
		t.Error("hold flag should reach the pad")
	}
}

// runMacro runs steps synchronously through the real engine with fake hooks.
func runMacro(t *testing.T, r *Runner, src string) (typed []string, err error) {
	t.Helper()
	var steps Steps
	if e := json.Unmarshal([]byte(src), &steps); e != nil {
		t.Fatal(e)
	}
	for _, s := range steps {
		if e := s.validate(); e != nil {
			t.Fatal(e)
		}
	}
	fakeMu.Lock()
	fakeTyped = nil
	fakeMu.Unlock()
	r.runJob(job{steps: steps, ui: macroUI{done: func(e error, _ bool) { err = e }}, tag: "t"})
	fakeMu.Lock()
	defer fakeMu.Unlock()
	// Text is typed in chunks so it can be cancelled; stitch it back for comparing.
	// Consecutive type steps therefore run together here.
	for _, e := range fakeTyped {
		if n := len(typed); n > 0 && strings.HasPrefix(e, "type:") && strings.HasPrefix(typed[n-1], "type:") {
			typed[n-1] += strings.TrimPrefix(e, "type:")
			continue
		}
		typed = append(typed, e)
	}
	return typed, err
}

func TestMacros(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var in struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(q.Body).Decode(&in)
		last := in.Messages[len(in.Messages)-1].Content
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{
			"content": in.Model + "|" + q.Header.Get("Authorization") + "|" + in.Messages[0].Role + "|" + last}}}})
	}))
	defer api.Close()
	t.Setenv("MORPHPAD_FAKE_SELECTION", `it's "quoted"; rm -rf /tmp/nope`)
	t.Setenv("TEST_KEY", "sk-test")
	asked := ""
	r := &Runner{dir: t.TempDir()}
	r.Ask = func(_ context.Context, title string, c []string) (string, bool) { asked = title; return c[1], true }
	r.Focus = func() Focus { return Focus{Bundle: "com.me.app", Title: "Export done", URL: "http://x"} }
	r.Live = func(n string) string { return map[string]string{"build": "failing"}[n] }
	r.AI = func() AIConfig {
		return AIConfig{Default: "echo", Providers: map[string]*AIProvider{
			"echo":  {Cmd: []string{"echo"}},
			"cat":   {Cmd: []string{"cat"}, Stdin: true},
			"http":  {URL: api.URL, Model: "m1", Key: "{{secret.TEST_KEY}}"},
			"blank": {URL: api.URL},
		}}
	}

	// Capture, branch on it, and prove a hostile selection can't escape the shell.
	typed, err := runMacro(t, r, `[
	  {"shell": "printf '%s' {{selection}}", "as": "sel"},
	  {"if": "{{live.build}}", "matches": "fail", "then": [{"type": "bad:{{sel}}"}], "else": [{"type": "good"}]},
	  {"if": "{{nothing}}", "then": [{"type": "never"}]} ]`)
	if err == nil || !strings.Contains(err.Error(), "unknown variable") {
		t.Errorf("unknown variable should fail the macro, got %v", err)
	}
	if len(typed) != 1 || typed[0] != "type:bad:it's \"quoted\"; rm -rf /tmp/nope" {
		t.Errorf("capture/if: %q", typed)
	}

	// Ask on the pad, loop, focus variables, truthiness, stop.
	typed, err = runMacro(t, r, `[
	  {"ask": "Deploy {{bundle}} where?", "choices": ["staging", "production"], "as": "target"},
	  {"repeat": 2, "steps": [{"type": "{{target}}"}]},
	  {"if": "false", "then": [{"type": "no"}], "else": [{"type": "{{title}}@{{url}}"}]},
	  {"shell": "exit 3", "ignore_error": true},
	  {"wait_for": {"app": "com\\.me", "title": "export"}},
	  {"stop": "done here"},
	  {"type": "unreachable"} ]`)
	if err != nil || asked != "Deploy com.me.app where?" {
		t.Errorf("ask: %v %q", err, asked)
	}
	if got := strings.Join(typed, ","); got != "type:productionproductionExport done@http://x" {
		t.Errorf("ask/repeat/if: %s", got)
	}

	// Failures stop the macro; wait_for times out rather than hanging.
	if typed, err = runMacro(t, r, `[{"shell": "echo oops >&2; exit 2"}, {"type": "after"}]`); err == nil || len(typed) != 0 || !strings.Contains(err.Error(), "oops") {
		t.Errorf("failing shell: %v %q", err, typed)
	}
	if _, err = runMacro(t, r, `[{"wait_for": {"title": "never there", "timeout": 150}}]`); err == nil {
		t.Error("wait_for should time out")
	}

	// AI: command providers by argument and by stdin, an HTTP provider with a
	// secret key, and last / paste with the clipboard put back.
	clipSet("mine")
	typed, err = runMacro(t, r, `[
	  {"ai": "hello {{selection}}", "as": "a"},
	  {"ai": "piped", "with": "cat", "system": "sys"},
	  {"type": "{{last}}"},
	  {"ai": "q", "with": "http", "system": "be brief", "as": "h"},
	  {"type": "{{h}}"},
	  {"paste": "{{a}}"},
	  {"copy": "kept {{clipboard}}"} ]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"type:sys\n\npipedm1|Bearer sk-test|system|q", "key:9:0x100000"}
	if strings.Join(typed, ",") != strings.Join(want, ",") {
		t.Errorf("ai: %q", typed)
	}
	if clipGet() != "kept mine" {
		t.Errorf("clipboard after paste/copy: %q", clipGet())
	}
	if _, err = runMacro(t, r, `[{"ai": "q", "with": "blank"}]`); err == nil || !strings.Contains(err.Error(), "no model") {
		t.Errorf("missing model: %v", err)
	}

	// Nonsense is caught when the config loads, not when the key is pressed.
	for _, bad := range []string{`{"type":"a","keys":"cmd+k"}`, `{"ask":"q"}`, `{"if":"x","matches":"("}`, `{"repeat":2}`, `{"type":"a","choices":["x"]}`, `{"shell":"x","as":"bad name"}`} {
		var s Step
		if json.Unmarshal([]byte(bad), &s) == nil && s.validate() == nil {
			t.Errorf("should not validate: %s", bad)
		}
	}
}

func TestCancel(t *testing.T) {
	r := &Runner{dir: t.TempDir()}
	done := make(chan error, 1)
	var steps Steps
	json.Unmarshal([]byte(`[{"shell": "sleep 20"}, {"type": "never"}]`), &steps)
	start := time.Now()
	go r.runJob(job{steps: steps, ui: macroUI{done: func(e error, _ bool) { done <- e }}, tag: "a#1"})
	time.Sleep(150 * time.Millisecond)
	if r.CancelIfRunning("a#1", time.Second) {
		t.Error("too young to cancel: a quick second tap should queue, not cancel")
	}
	if r.CancelIfRunning("other#2", 0) {
		t.Error("a different tile must not cancel it")
	}
	if !r.CancelIfRunning("a#1", 0) {
		t.Fatal("should cancel")
	}
	select {
	case err := <-done:
		if err != nil || time.Since(start) > 5*time.Second {
			t.Errorf("cancel: %v after %s", err, time.Since(start))
		}
	case <-time.After(6 * time.Second):
		t.Fatal("macro didn't stop")
	}
}

func TestTriggersValidate(t *testing.T) {
	ok := `{"triggers":[{"on":"every","every":60,"do":{"notify":"x"}},{"on":"value","name":"build","matches":"fail","do":[{"notify":"{{live.build}}"}]},{"on":"unlock","do":{"goto":"auto"}}]}`
	if _, err := ParseConfig([]byte(ok)); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{`{"triggers":[{"on":"every","every":1,"do":{"notify":"x"}}]}`, `{"triggers":[{"on":"layout","do":{"notify":"x"}}]}`,
		`{"triggers":[{"on":"sometimes","do":{"notify":"x"}}]}`, `{"triggers":[{"on":"start"}]}`, `{"brightness":5}`} {
		if _, err := ParseConfig([]byte(bad)); err == nil {
			t.Errorf("should not load: %s", bad)
		}
	}
}
