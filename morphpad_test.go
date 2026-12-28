package main

import (
	"os"
	"testing"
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
	raw, err := os.ReadFile("morphpad.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseConfig(raw)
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
		if got := c.Resolve(tc.bundle, tc.title).Name; got != tc.want {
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
	raw, _ := os.ReadFile("morphpad.json")
	c, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	all := c.All()
	if len(all) != 4 || all[3].Name != "Terminal / ssh" {
		t.Fatalf("unexpected menu: %+v", all)
	}
	if c.Cols*c.Rows != 4 {
		t.Fatalf("shipped config should be four keys per page")
	}
}

func TestIcons(t *testing.T) {
	raw, _ := os.ReadFile("morphpad.json")
	c, err := ParseConfig(raw)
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
