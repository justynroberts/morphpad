package main

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The pairing token is a random secret shared by this Mac and the pad. It is
// created by `morphpad wifi` and handed to the pad over USB. On macOS it lives
// in the Keychain; elsewhere (the simulator, tests) in a private file next to
// the config.

const tokenName = "PAD_TOKEN"

func tokenFile(dir string) string { return filepath.Join(dir, ".morphpad-token") }

func tokenGet(dir string) string {
	if v := os.Getenv("MORPHPAD_TOKEN"); v != "" {
		return v
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("security", "find-generic-password", "-s", "morphpad", "-a", tokenName, "-w").Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	b, _ := os.ReadFile(tokenFile(dir))
	return strings.TrimSpace(string(b))
}

func tokenNew(dir string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b)
	if runtime.GOOS == "darwin" {
		return t, exec.Command("security", "add-generic-password", "-U", "-s", "morphpad", "-a", tokenName, "-w", t).Run()
	}
	return t, os.WriteFile(tokenFile(dir), []byte(t+"\n"), 0o600)
}

func tokenForget(dir string) {
	if runtime.GOOS == "darwin" {
		exec.Command("security", "delete-generic-password", "-s", "morphpad", "-a", tokenName).Run()
	}
	os.Remove(tokenFile(dir))
}
