//go:build !windows

package main

func requestShow() {}

func windowLoop(url string, showNow bool) {
	if showNow {
		openBrowser(url)
	}
	select {}
}
