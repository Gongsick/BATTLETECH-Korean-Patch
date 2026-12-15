//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

func consoleUTF8()         {}
func steamRoots() []string { return nil }
func modsDir() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents", "My Games", "BattleTech", "mods")
}
