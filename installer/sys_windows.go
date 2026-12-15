//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

func consoleUTF8() {
	k := syscall.NewLazyDLL("kernel32.dll")
	k.NewProc("SetConsoleOutputCP").Call(65001)
	k.NewProc("SetConsoleCP").Call(65001)
}

func regStr(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	if strings.Contains(v, "%") {
		if e, err := registry.ExpandString(v); err == nil {
			v = e
		}
	}
	return filepath.Clean(strings.ReplaceAll(v, "/", `\`))
}

func steamRoots() []string {
	var r []string
	for _, s := range []string{
		regStr(registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"),
		regStr(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"),
		regStr(registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"),
	} {
		if s != "" && s != "." {
			r = append(r, s)
		}
	}
	return r
}

func modsDir() string {
	docs := regStr(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, "Personal")
	if docs == "" || docs == "." {
		docs = filepath.Join(os.Getenv("USERPROFILE"), "Documents")
	}
	return filepath.Join(docs, "My Games", "BattleTech", "mods")
}
