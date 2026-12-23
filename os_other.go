//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
)

func openBrowser(url string) {
	if runtime.GOOS == "darwin" {
		exec.Command("open", url).Start()
		return
	}
	exec.Command("xdg-open", url).Start()
}

func openURL(u string) { openBrowser(u) }

func desktopNotify(title, msg string) {
	fmt.Println("[notification]", title, "-", msg)
	exec.Command("notify-send", title, msg).Run()
}

func autostartSupported() bool   { return false }
func autostartOn() bool          { return false }
func setAutostart(on bool) error { return fmt.Errorf("not supported here") }

func shortcutsOn() bool    { return false }
func makeShortcuts() error { return fmt.Errorf("not supported here") }

func openPath(p string) { exec.Command("xdg-open", p).Start() }

func startupFile() string     { return "" }
func shortcutPaths() []string { return nil }

func runSetup(p string) error { return fmt.Errorf("not supported here") }
