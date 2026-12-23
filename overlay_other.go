//go:build !windows

package main

// The floating goal window is Windows-only.
func overlayLoop()     {}
func overlayResetPos() {}
