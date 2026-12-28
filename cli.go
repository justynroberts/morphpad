package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var subcommands = map[string]func([]string){
	"sim":       runSim,
	"wifi":      runWifi,
	"learn":     runLearn,
	"new":       runNew,
	"watch":     runWatch,
	"check":     runCheck,
	"icons":     runIcons,
	"set":       runSet,
	"secret":    runSecret,
	"install":   func(a []string) { runInstall(a, false) },
	"uninstall": func(a []string) { runInstall(a, true) },
}

func die(v ...any) {
	fmt.Fprintln(os.Stderr, v...)
	os.Exit(1)
}

// runWatch prints what the daemon sees as you move around: the bundle id and
// window title (and tab URL in a browser) you need for writing contexts.
func runWatch(args []string) {
	ch := make(chan Focus, 8)
	go watchFocus(200*time.Millisecond, ch)
	fmt.Println("Switch between apps and windows. Ctrl+C to stop.")
	for f := range ch {
		if f.URL == "" {
			f.URL = browserURL(f.Bundle)
		}
		fmt.Printf("bundle  %s\ntitle   %s\n", f.Bundle, f.Title)
		if f.URL != "" {
			fmt.Printf("url     %s\n", f.URL)
		}
		fmt.Println()
	}
}

const scaffold = `{
  // Layout for %[1]s. Save and the pad updates; a typo is logged and ignored.
  // Icons:    morphpad icons <word>
  // Titles:   morphpad watch
  // Teach it: morphpad learn
%[2]s  "name": %[3]q,
  "icon": "app-window",
  "keys": [
    { "label": "save",  "sub": "cmd+s", "icon": "floppy-disk", "tone": "accent", "do": { "keys": "cmd+s" } },
    { "label": "undo",  "sub": "cmd+z", "icon": "arrow-u-up-left", "do": { "keys": "cmd+z" }, "hold": { "keys": "cmd+shift+z" } },
    { "label": "find",  "sub": "cmd+f", "icon": "magnifying-glass", "do": { "keys": "cmd+f" } },
    { "label": "close", "sub": "cmd+w", "icon": "x-circle", "tone": "warn", "confirm": true, "do": { "keys": "cmd+w" } }

    // A tile your app drives itself. From the app or a script:  morphpad set %[4]s-status "passing"
    // or:  curl -d passing http://127.0.0.1:7792/set/%[4]s-status
    // , { "label": "status", "icon": "pulse", "do": { "keys": "cmd+r" },
    //     "live": { "push": "%[4]s-status", "states": [
    //       { "match": "fail", "tone": "warn" }, { "match": "pass", "color": "#2DA44E" } ] } }
  ],
  "contexts": [
    // Different keys when the window title matches.
    // { "title": "Settings", "name": "settings", "keys": [ ] }
  ]
}
`

// runNew scaffolds layouts/<name>.json for a native app (by bundle id, or
// whatever is frontmost) or a web app (by URL pattern, in any browser).
func runNew(args []string) {
	fs := flag.NewFlagSet("new", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	bundle := fs.String("bundle", "", "bundle id of a native app")
	url := fs.String("url", "", "URL pattern of a web app, e.g. localhost:5173")
	title := fs.String("title", "", "window title pattern, for one window of any app")
	fs.Parse(args)
	name := strings.Join(fs.Args(), " ")
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		die(err)
	}
	match := ""
	switch {
	case *url != "":
		match = fmt.Sprintf("  \"url\": %q,\n", *url)
	case *title != "" && *bundle == "":
		die("-title needs -bundle too, so it knows which app's windows to look at")
	default:
		if *bundle == "" {
			fmt.Println("Switch to the app. Taking whatever is in front in 4 seconds...")
			time.Sleep(4 * time.Second)
			_, b, n, ok := frontApp()
			if !ok {
				die("Couldn't see the front app (needs macOS and Accessibility permission). Pass -bundle or -url instead.")
			}
			*bundle = b
			if name == "" {
				name = n
			}
		}
		match = fmt.Sprintf("  \"bundle\": %q,\n", *bundle)
		if *title != "" {
			match += fmt.Sprintf("  \"title\": %q,\n", *title)
		}
	}
	if name == "" {
		die("usage: morphpad new [-bundle ID | -url PATTERN] Name")
	}
	file := filepath.Join(cfg.LayoutsDir, slug(name)+".json")
	if _, err := os.Stat(file); err == nil {
		die(file, "already exists")
	}
	if err := os.MkdirAll(cfg.LayoutsDir, 0o755); err != nil {
		die(err)
	}
	if err := os.WriteFile(file, []byte(fmt.Sprintf(scaffold, name, match, name, slug(name))), 0o644); err != nil {
		die(err)
	}
	fmt.Println("wrote", file)
}

// runCheck validates the config and layouts folder and summarises them.
func runCheck(args []string) {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	fs.Parse(args)
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		die(err)
	}
	icons := newIconStore(cfg.Icons)
	missing := map[string]bool{}
	per := cfg.Cols * cfg.Rows
	fmt.Printf("%-28s %5s %5s %5s\n", "LAYOUT", "KEYS", "PAGES", "LIVE")
	for _, r := range cfg.All() {
		live := 0
		for _, k := range r.Keys {
			if k == nil {
				continue
			}
			names := []string{k.Icon}
			if k.Live != nil {
				live++
				for _, st := range k.Live.States {
					names = append(names, st.Icon)
				}
			}
			for _, n := range names {
				if n != "" && !missing[n] {
					if _, err := os.Stat(filepath.Join(icons.dir, n+".png")); err != nil {
						missing[n] = true
					}
				}
			}
		}
		fmt.Printf("%-28s %5d %5d %5d\n", r.Name, len(r.Keys), (len(r.Keys)+per-1)/per, live)
	}
	if len(missing) > 0 {
		var m []string
		for n := range missing {
			m = append(m, n)
		}
		sort.Strings(m)
		die("missing icons:", strings.Join(m, ", "))
	}
	fmt.Println("ok")
}

func runIcons(args []string) {
	fs := flag.NewFlagSet("icons", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	fs.Parse(args)
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		die(err)
	}
	q := strings.ToLower(strings.Join(fs.Args(), " "))
	files, _ := filepath.Glob(filepath.Join(cfg.Icons, "*.png"))
	n := 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".png")
		if strings.Contains(name, q) {
			fmt.Printf("%-26s", name)
			if n++; n%3 == 0 {
				fmt.Println()
			}
		}
	}
	if n%3 != 0 {
		fmt.Println()
	}
	if n == 0 {
		fmt.Println("no match. Any PNG with a transparent background dropped into", cfg.Icons, "works.")
	}
}

// runSet pushes a value to a tile through the running daemon:
//
//	morphpad set build-status passing "main"     (label line, then sub line)
func runSet(args []string) {
	fs := flag.NewFlagSet("set", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	fs.Parse(args)
	if fs.NArg() < 2 {
		die("usage: morphpad set NAME VALUE [SECOND LINE ...]")
	}
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		die(err)
	}
	body := strings.Join(fs.Args()[1:], "\n")
	req, _ := http.NewRequest(http.MethodPost, "http://"+cfg.API+"/set/"+fs.Arg(0), bytes.NewBufferString(body))
	req.Header.Set("X-Morphpad-Token", tokenGet(cfg.dir))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		die("is the daemon running?", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		die("daemon said", resp.Status)
	}
}

// runSecret keeps API keys in the Keychain, where macros read them as
// {{secret.NAME}}. The value is typed at the Keychain tool's own prompt, so it
// never appears in a command line, a config file or this program's memory.
func runSecret(args []string) {
	if len(args) != 2 || (args[0] != "set" && args[0] != "rm") {
		die("usage: morphpad secret set NAME   |   morphpad secret rm NAME")
	}
	var c *exec.Cmd
	if args[0] == "set" {
		fmt.Println("Type or paste the value at the prompt.")
		c = exec.Command("security", "add-generic-password", "-U", "-s", "morphpad", "-a", args[1], "-w")
	} else {
		c = exec.Command("security", "delete-generic-password", "-s", "morphpad", "-a", args[1])
	}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		die("keychain:", err)
	}
}

const launchLabel = "local.morphpad"

func launchPlist(exe, cfg, logFile string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>-config</string><string>%s</string></array>
  <key>WorkingDirectory</key><string>%s</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, launchLabel, exe, cfg, filepath.Dir(cfg), logFile, logFile)
}

// runInstall makes the daemon start at login as a launchd agent.
func runInstall(args []string, remove bool) {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	cfgPath := fs.String("config", "morphpad.json", "config file")
	fs.Parse(args)
	home, _ := os.UserHomeDir()
	plist := filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist")
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	if remove {
		exec.Command("launchctl", "bootout", domain+"/"+launchLabel).Run()
		os.Remove(plist)
		fmt.Println("removed", plist)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		die(err)
	}
	cfg, err := filepath.Abs(*cfgPath)
	if err != nil {
		die(err)
	}
	if _, err := LoadConfig(cfg); err != nil {
		die(err)
	}
	body := launchPlist(exe, cfg, filepath.Join(home, "Library", "Logs", "morphpad.log"))
	if runtime.GOOS != "darwin" {
		fmt.Print(body)
		die("launchd is macOS only; that's the plist it would install")
	}
	os.MkdirAll(filepath.Dir(plist), 0o755)
	if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
		die(err)
	}
	exec.Command("launchctl", "bootout", domain+"/"+launchLabel).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput(); err != nil {
		die("launchctl:", err, string(out))
	}
	fmt.Println("installed, starts at login. Log: ~/Library/Logs/morphpad.log")
	fmt.Println("Now give", exe, "Accessibility permission. Run this way, the binary needs it itself, not your terminal.")
}
