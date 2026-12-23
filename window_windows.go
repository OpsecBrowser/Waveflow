//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
)

var pDwmSet = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

func colorRef(h string) (uint32, bool) {
	v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(h), "#"), 16, 32)
	if err != nil || len(strings.TrimPrefix(strings.TrimSpace(h), "#")) != 6 {
		return 0, false
	}
	return uint32(v>>16&255 | v&0xff00 | (v&255)<<16), true
}

// setCaption paints the native title bar in the theme's colours (Windows 11).
func setCaption(hwnd uintptr, bg, fg string, dark bool) {
	if pDwmSet.Find() != nil {
		return
	}
	d := uint32(0)
	if dark {
		d = 1
	}
	pDwmSet.Call(hwnd, 20, uintptr(unsafe.Pointer(&d)), 4)
	for attr, c := range map[uintptr]string{35: bg, 34: bg, 36: fg} {
		if v, ok := colorRef(c); ok {
			pDwmSet.Call(hwnd, attr, uintptr(unsafe.Pointer(&v)), 4)
		}
	}
}

func init() {
	// Per-monitor DPI awareness so Windows doesn't stretch (blur) the window on 125%+ scaling.
	if p := syscall.NewLazyDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

var showCh = make(chan struct{}, 1)

// requestShow asks the window loop to open the window (or does nothing if one is already queued).
func requestShow() {
	select {
	case showCh <- struct{}{}:
	default:
	}
}

var windowOpen bool

// windowLoop runs the app's own window (WebView2, built into Windows) on the
// main thread. Closing the window keeps WaveFlow running in the background
// for reminders and phone sync; opening the app again brings the window back.
func windowLoop(url string, showNow bool) {
	runtime.LockOSThread()
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required --disable-features=msSmartScreenProtection")
	data := filepath.Join(os.Getenv("LOCALAPPDATA"), "UploadPlanner", "app")
	if showNow {
		requestShow()
	}
	for range showCh {
		if windowOpen {
			continue
		}
		w := webview2.NewWithOptions(webview2.WebViewOptions{
			AutoFocus: true,
			DataPath:  data,
			WindowOptions: webview2.WindowOptions{
				Title:  "WaveFlow",
				Width:  uint(1240 * dpiScale()),
				Height: uint(860 * dpiScale()),
				IconId: 1,
				Center: true,
			},
		})
		if w == nil {
			// WebView2 isn't installed on this PC: fall back to an Edge/Chrome app window.
			openBrowser(url)
			continue
		}
		windowOpen = true
		hwnd := uintptr(w.Window())
		w.Bind("wfTitle", func(bg, fg string, dark bool) {
			w.Dispatch(func() { setCaption(hwnd, bg, fg, dark) })
		})
		w.Navigate(url)
		w.Run()
		w.Destroy()
		windowOpen = false
		trayHint()
	}
}
