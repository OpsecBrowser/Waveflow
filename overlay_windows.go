//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The floating goal window: a small translucent always-on-top panel showing
// what's left today and the running timer. It can be made click-through so it
// sits on the screen like part of a game HUD. Ctrl+Alt+W flips click-through.

var (
	u32 = syscall.NewLazyDLL("user32.dll")
	g32 = syscall.NewLazyDLL("gdi32.dll")
	k32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx            = u32.NewProc("RegisterClassExW")
	pCreateWindowEx             = u32.NewProc("CreateWindowExW")
	pDefWindowProc              = u32.NewProc("DefWindowProcW")
	pGetMessage                 = u32.NewProc("GetMessageW")
	pTranslateMessage           = u32.NewProc("TranslateMessage")
	pDispatchMessage            = u32.NewProc("DispatchMessageW")
	pShowWindow                 = u32.NewProc("ShowWindow")
	pSetWindowPos               = u32.NewProc("SetWindowPos")
	pSetLayeredWindowAttributes = u32.NewProc("SetLayeredWindowAttributes")
	pSetWindowLong              = u32.NewProc("SetWindowLongW")
	pGetWindowLong              = u32.NewProc("GetWindowLongW")
	pInvalidateRect             = u32.NewProc("InvalidateRect")
	pBeginPaint                 = u32.NewProc("BeginPaint")
	pEndPaint                   = u32.NewProc("EndPaint")
	pSetTimer                   = u32.NewProc("SetTimer")
	pRegisterHotKey             = u32.NewProc("RegisterHotKey")
	pGetWindowRect              = u32.NewProc("GetWindowRect")
	pFillRect                   = u32.NewProc("FillRect")
	pDrawText                   = u32.NewProc("DrawTextW")
	pSetWindowRgn               = u32.NewProc("SetWindowRgn")
	pGetSystemMetrics           = u32.NewProc("GetSystemMetrics")
	pLoadCursor                 = u32.NewProc("LoadCursorW")
	pGetDpiForSystem            = u32.NewProc("GetDpiForSystem")
	pGetModuleHandle            = k32.NewProc("GetModuleHandleW")

	pCreateCompatibleDC     = g32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = g32.NewProc("CreateCompatibleBitmap")
	pSelectObject           = g32.NewProc("SelectObject")
	pBitBlt                 = g32.NewProc("BitBlt")
	pDeleteObject           = g32.NewProc("DeleteObject")
	pDeleteDC               = g32.NewProc("DeleteDC")
	pCreateSolidBrush       = g32.NewProc("CreateSolidBrush")
	pCreateFont             = g32.NewProc("CreateFontW")
	pSetTextColor           = g32.NewProc("SetTextColor")
	pSetBkMode              = g32.NewProc("SetBkMode")
	pCreateRoundRectRgn     = g32.NewProc("CreateRoundRectRgn")
	pRoundRect              = g32.NewProc("RoundRect")
	pCreatePen              = g32.NewProc("CreatePen")
	pGetStockObject         = g32.NewProc("GetStockObject")
)

const (
	wsPopup         = 0x80000000
	wsExLayered     = 0x00080000
	wsExTopmost     = 0x00000008
	wsExToolwindow  = 0x00000080
	wsExTransparent = 0x00000020
	wsExNoActivate  = 0x08000000
	gwlExStyle      = -20
	wmPaint         = 0x000F
	wmTimer         = 0x0113
	wmHotkey        = 0x0312
	wmNcHitTest     = 0x0084
	wmExitSizeMove  = 0x0232
	wmEraseBkgnd    = 0x0014
	wmRButtonUp     = 0x0205
	htCaption       = 2
	lwaAlpha        = 2
	swHide          = 0
	swShowNA        = 8
	swpNoActivate   = 0x0010
	swpNoZOrder     = 0x0004
	swpFrameChanged = 0x0020
	dtLeft          = 0
	dtRight         = 2
	dtSingleLine    = 0x20
	dtVCenter       = 4
	dtEndEllipsis   = 0x8000
	dtNoPrefix      = 0x800
	modAlt          = 1
	modCtrl         = 2
	modNoRepeat     = 0x4000
)

type wndClassEx struct {
	Size, Style                uint32
	WndProc                    uintptr
	ClsExtra, WndExtra         int32
	Instance, Icon, Cursor, Bg uintptr
	MenuName, ClassName        *uint16
	IconSm                     uintptr
}
type point struct{ X, Y int32 }
type msgT struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}
type rect struct{ L, T, R, B int32 }
type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type ovSettings struct {
	On      bool    `json:"on"`
	Through bool    `json:"through"`
	Opacity float64 `json:"opacity"`
	Size    string  `json:"size"`
	Scale   float64 `json:"scale"`
	Width   float64 `json:"width"`
	Timer   bool    `json:"timer"`
	NoGoals bool    `json:"noGoals"`
	NoSws   bool    `json:"noSws"`
	Bg      string  `json:"bg"`
	Style   string  `json:"style"`
	Accent  string  `json:"accent"`
	Corners string  `json:"corners"`
	NoNext  bool    `json:"noNext"`
	NoBar   bool    `json:"noBar"`
	Post    bool    `json:"post"`
	Streak  bool    `json:"streak"`
	Clock   bool    `json:"clock"`
}

type ovLine struct {
	name, sub string
	u, g      int
}

type ovTheme struct {
	Bg   string `json:"bg"`
	Surf string `json:"surf"`
	Ink  string `json:"ink"`
	Mute string `json:"mute"`
	Acc  string `json:"acc"`
	Hi   string `json:"hi"`
	Ok   string `json:"ok"`
}

type ovState struct {
	ov     ovSettings
	skin   string
	lines  []ovLine
	next   string
	th     ovTheme
	prog   [2]int
	timer  string
	tlab   string
	date   bool
	sws    [][2]string
	streak int
	post   string
}

var (
	ovHwnd    uintptr
	ovFlip    bool
	ovCur     ovState
	ovShown   bool
	ovThrough bool
	ovW, ovH  int32
	ovScale   = 1.0
)

func rgb(hex string) uintptr {
	var r, g, b uint8
	fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b)
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

func ovAccent(skin string) string {
	switch skin {
	case "lostrec":
		return "#e0607e"
	case "instant":
		return "#e94b3c"
	case "clapper":
		return "#f5c518"
	case "m3":
		return "#b69df8"
	case "term":
		return "#39ff6a"
	case "block":
		return "#5fa83b"
	}
	return "#5ab4ea"
}

func posFile() string { return filepath.Join(filepath.Dir(exePath), "overlay-pos.txt") }

// readOverlay builds what the panel shows from the synced settings and status.
func readOverlay() ovState {
	mu.Lock()
	defer mu.Unlock()
	var s struct {
		Overlay ovSettings `json:"overlay"`
		Skin    string     `json:"skin"`
		Timer   struct {
			Mode  string  `json:"mode"`
			Run   bool    `json:"run"`
			Since int64   `json:"since"`
			Acc   int64   `json:"acc"`
			Dur   float64 `json:"dur"`
			Label string  `json:"label"`
		} `json:"timer"`
	}
	var st struct {
		Date  string `json:"date"`
		Chans []struct {
			Name string `json:"name"`
			Prog map[string]struct {
				U   int    `json:"u"`
				G   int    `json:"g"`
				Per string `json:"per"`
			} `json:"prog"`
		} `json:"chans"`
		Types map[string]struct {
			One  string `json:"one"`
			Many string `json:"many"`
		} `json:"types"`
		Next   string `json:"next"`
		Streak int    `json:"streak"`
		Posts  []struct {
			At int64  `json:"at"`
			L  string `json:"l"`
		} `json:"posts"`
		Theme ovTheme `json:"theme"`
		Sws   []struct {
			L string `json:"l"`
			B int64  `json:"b"`
		} `json:"sws"`
	}
	if d, ok := docs["settings"]; ok {
		json.Unmarshal(d.V, &s)
	}
	if d, ok := docs["status"]; ok {
		json.Unmarshal(d.V, &st)
	}
	o := ovState{ov: s.Overlay, skin: s.Skin, date: st.Date == time.Now().Format("2006-01-02"), next: st.Next, th: st.Theme, streak: st.Streak}
	for _, p := range st.Posts {
		if d := p.At - time.Now().UnixMilli(); d > 0 {
			m := d / 60000
			if m >= 60 {
				o.post = fmt.Sprintf("Next post in %dh %02dm", m/60, m%60)
			} else {
				o.post = fmt.Sprintf("Next post in %d min", m+1)
			}
			break
		}
	}
	for _, c := range st.Chans {
		var keys []string
		for k := range c.Prog {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			rank := func(k string) int {
				if k == "shorts" {
					return 0
				}
				if k == "videos" {
					return 1
				}
				return 2
			}
			if rank(keys[i]) != rank(keys[j]) {
				return rank(keys[i]) < rank(keys[j])
			}
			return keys[i] < keys[j]
		})
		var bits []string
		cu, cg := 0, 0
		for _, k := range keys {
			p := c.Prog[k]
			if p.G <= 0 {
				continue
			}
			left := p.G - p.U
			if !o.date && p.Per == "day" {
				left, p.U = p.G, 0
			}
			if left < 0 {
				left = 0
			}
			name := k
			if t, ok := st.Types[k]; ok && t.Many != "" {
				name = t.Many
				if left == 1 {
					name = t.One
				}
			}
			per := ""
			if p.Per == "week" {
				per = " this wk"
			} else if p.Per == "month" {
				per = " this mo"
			}
			if left == 0 {
				bits = append(bits, "✓ "+name+per)
			} else {
				bits = append(bits, fmt.Sprintf("%d %s%s", left, strings.ToLower(name), per))
			}
			if p.Per == "day" {
				u := p.U
				if u > p.G {
					u = p.G
				}
				o.prog[0] += u
				o.prog[1] += p.G
				cu += u
				cg += p.G
			}
		}
		if len(bits) > 0 {
			o.lines = append(o.lines, ovLine{c.Name, strings.Join(bits, ", "), cu, cg})
		}
	}
	for _, w := range st.Sws {
		if len(o.sws) < 4 {
			o.sws = append(o.sws, [2]string{w.L, clock((time.Now().UnixMilli() - w.B) / 1000)})
		}
	}
	if s.Timer.Run || s.Timer.Acc > 0 {
		el := s.Timer.Acc
		if s.Timer.Run {
			el += time.Now().UnixMilli() - s.Timer.Since
		}
		ms := el
		if s.Timer.Mode == "cd" {
			ms = int64(s.Timer.Dur*60000) - el
			if ms < 0 {
				ms = 0
			}
		}
		o.timer = clock(ms / 1000)
		lab := s.Timer.Label
		if lab == "" {
			lab = "Timer"
		}
		if s.Timer.Mode != "cd" {
			lab = "Stopwatch, " + lab
		}
		if !s.Timer.Run {
			lab += " (paused)"
		}
		o.tlab = lab
	}
	return o
}

func clock(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func ovWidth(o ovState) float64 {
	if o.ov.Width >= 220 && o.ov.Width <= 480 {
		return o.ov.Width
	}
	return 300
}

func sc(v float64) int32 { return int32(v*ovScale + 0.5) }

func ovLayout(o ovState) (int32, int32) {
	k := o.ov.Scale
	if k < 0.6 || k > 1.8 {
		k = map[string]float64{"s": 0.85, "l": 1.25}[o.ov.Size]
		if k == 0 {
			k = 1
		}
	}
	ovScale = k * dpiScale()
	timer := o.timer != "" && o.ov.Timer
	switch o.ov.Style {
	case "compact":
		return sc(ovWidth(o)), sc(60)
	case "ring":
		h := 196.0
		if timer {
			h += 30
		}
		return sc(176), sc(h)
	}
	h := 16 + 56 + 12.0
	if o.prog[1] > 0 && !o.ov.NoBar {
		h += 18
	}
	if !o.ov.NoGoals {
		h += 44 * float64(len(o.lines))
	}
	if timer {
		h += 62
	}
	if !o.ov.NoSws {
		h += 30 * float64(len(o.sws))
	}
	if (o.ov.Post && o.post != "") || (o.ov.Streak && o.streak > 0) {
		h += 30
	}
	if ovThrough {
		h += 20
	}
	return sc(ovWidth(o)), sc(h + 4)
}

func dpiScale() float64 {
	if pGetDpiForSystem.Find() == nil {
		if d, _, _ := pGetDpiForSystem.Call(); d > 0 {
			return float64(d) / 96
		}
	}
	return 1
}

func text(dc uintptr, s string, r rect, flags uintptr) {
	p, _ := syscall.UTF16PtrFromString(s)
	pDrawText.Call(dc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|dtNoPrefix)
}

func font(px float64, weight int) uintptr {
	f, _ := syscall.UTF16PtrFromString("Segoe UI Variable Display")
	h, _, _ := pCreateFont.Call(uintptr(-sc(px)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(f)))
	return h
}

func fill(dc uintptr, r rect, col uintptr) {
	b, _, _ := pCreateSolidBrush.Call(col)
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), b)
	pDeleteObject.Call(b)
}

func round(dc uintptr, r rect, rad int32, col uintptr) {
	b, _, _ := pCreateSolidBrush.Call(col)
	nullPen, _, _ := pGetStockObject.Call(8) // NULL_PEN
	ob, _, _ := pSelectObject.Call(dc, b)
	op, _, _ := pSelectObject.Call(dc, nullPen)
	pRoundRect.Call(dc, uintptr(r.L), uintptr(r.T), uintptr(r.R+1), uintptr(r.B+1), uintptr(rad), uintptr(rad))
	pSelectObject.Call(dc, ob)
	pSelectObject.Call(dc, op)
	pDeleteObject.Call(b)
}

func pick(v, def string) string {
	if len(v) == 7 && v[0] == '#' {
		return v
	}
	return def
}

func ovPaint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	o := ovCur
	w, h := ovW, ovH
	mdc, _, _ := pCreateCompatibleDC.Call(hdc)
	bmp, _, _ := pCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	old, _, _ := pSelectObject.Call(mdc, bmp)
	t := o.th
	bg, card, ink, mute, acc, ok := pick(t.Bg, "#16111f"), pick(t.Surf, "#241b31"), pick(t.Ink, "#ffffff"), pick(t.Mute, "#b9adc9"), pick(t.Acc, ovAccent(o.skin)), pick(t.Ok, "#3fbf7f")
	switch o.ov.Bg {
	case "dark":
		bg, card, ink, mute = "#16111f", "#241b31", "#ffffff", "#b9adc9"
	case "black":
		bg, card, ink, mute = "#000000", "#141414", "#ffffff", "#a8a8a8"
	case "light":
		bg, card, ink, mute = "#f7f8fb", "#eceff4", "#15121c", "#5b5568"
	}
	if len(o.ov.Accent) == 7 {
		acc = o.ov.Accent
	}
	fill(mdc, rect{0, 0, w, h}, rgb(bg))
	g, hasG := newGfx(mdc)
	if o.ov.Style == "compact" || o.ov.Style == "ring" {
		ovPaintSmall(mdc, g, hasG, o, w, h, ink, mute, acc, ok)
		if hasG {
			g.done()
		}
		pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mdc, 0, 0, 0x00CC0020)
		pSelectObject.Call(mdc, old)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mdc)
		return
	}
	pSetBkMode.Call(mdc, 1)
	pad := sc(16)
	x, y := pad, pad
	W := float64(w)
	frac := 0.0
	if o.prog[1] > 0 {
		frac = float64(o.prog[0]) / float64(o.prog[1])
	}
	// ring
	rr := float64(sc(24))
	if hasG {
		col := acc
		if frac >= 1 {
			col = ok
		}
		g.ring(float64(x)+rr+2, float64(y)+rr+2, rr, float64(sc(6)), frac, argb(ink, 40), argb(col, 255))
	}
	fs := font(12, 700)
	of, _, _ := pSelectObject.Call(mdc, fs)
	pSetTextColor.Call(mdc, rgb(ink))
	pct := "–"
	if o.prog[1] > 0 {
		pct = fmt.Sprintf("%d%%", int(frac*100+0.5))
	}
	text(mdc, pct, rect{x, y, x + int32(rr*2) + 4, y + int32(rr*2) + 4}, 1|dtSingleLine|dtVCenter)
	tx := x + int32(rr*2) + sc(14)
	left := o.prog[1] - o.prog[0]
	head := "Today"
	if o.prog[1] > 0 {
		if left > 0 {
			head = fmt.Sprintf("%d left today", left)
		} else {
			head = "All done today"
		}
	}
	fb := font(18, 800)
	pSelectObject.Call(mdc, fb)
	pSetTextColor.Call(mdc, rgb(ink))
	text(mdc, head, rect{tx, y + sc(2), w - pad, y + sc(28)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
	fv := font(12.5, 500)
	pSelectObject.Call(mdc, fv)
	pSetTextColor.Call(mdc, rgb(mute))
	sub := o.next
	if sub == "" || o.ov.NoNext {
		sub = time.Now().Format("Monday, 2 Jan")
	}
	text(mdc, sub, rect{tx, y + sc(28), w - pad, y + sc(50)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
	if o.ov.Clock {
		pSelectObject.Call(mdc, fs)
		pSetTextColor.Call(mdc, rgb(acc))
		text(mdc, time.Now().Format("15:04"), rect{tx, y + sc(2), w - pad, y + sc(28)}, dtRight|dtSingleLine|dtVCenter)
	}
	y += sc(56) + sc(8)
	// segmented day bar
	if o.prog[1] > 0 && hasG && !o.ov.NoBar {
		n := o.prog[1]
		if n > 12 {
			n = 12
		}
		gap := float64(sc(5))
		sw := (W - float64(2*pad) - gap*float64(n-1)) / float64(n)
		filled := int(frac*float64(n) + 0.001)
		for q := 0; q < n; q++ {
			c := argb(ink, 30)
			if q < filled {
				c = argb(acc, uint32(150+105*(q+1)/n))
				if frac >= 1 {
					c = argb(ok, 255)
				}
			}
			g.round(float64(pad)+float64(q)*(sw+gap), float64(y), sw, float64(sc(8)), float64(sc(4)), c)
		}
		y += sc(18)
	}
	fn := font(13, 700)
	if !o.ov.NoGoals {
		for _, l := range o.lines {
			if hasG {
				g.round(float64(x), float64(y), W-float64(2*pad), float64(sc(38)), float64(sc(12)), argb(card, 255))
			}
			pSelectObject.Call(mdc, fn)
			pSetTextColor.Call(mdc, rgb(ink))
			text(mdc, l.name, rect{x + sc(12), y + sc(3), w - pad - sc(60), y + sc(20)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
			if l.g > 0 {
				pSetTextColor.Call(mdc, rgb(acc))
				text(mdc, fmt.Sprintf("%d/%d", l.u, l.g), rect{x, y + sc(3), w - pad - sc(12), y + sc(20)}, dtRight|dtSingleLine|dtVCenter)
			}
			pSelectObject.Call(mdc, fv)
			pSetTextColor.Call(mdc, rgb(mute))
			text(mdc, l.sub, rect{x + sc(12), y + sc(19), w - pad - sc(12), y + sc(35)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
			y += sc(44)
		}
	}
	if o.timer != "" && o.ov.Timer {
		if hasG {
			g.round(float64(x), float64(y), W-float64(2*pad), float64(sc(54)), float64(sc(14)), argb(acc, 40))
			g.dot(float64(x+sc(18)), float64(y+sc(27)), float64(sc(4)), argb(acc, 255))
		}
		ft := font(26, 800)
		pSelectObject.Call(mdc, ft)
		pSetTextColor.Call(mdc, rgb(acc))
		text(mdc, o.timer, rect{x, y, w - pad - sc(14), y + sc(54)}, dtRight|dtSingleLine|dtVCenter)
		pSelectObject.Call(mdc, fv)
		pSetTextColor.Call(mdc, rgb(ink))
		text(mdc, o.tlab, rect{x + sc(30), y, w - pad - sc(110), y + sc(54)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
		pDeleteObject.Call(ft)
		y += sc(62)
	}
	if !o.ov.NoSws {
		for _, sw := range o.sws {
			if hasG {
				g.round(float64(x), float64(y), W-float64(2*pad), float64(sc(24)), float64(sc(12)), argb(card, 255))
				g.dot(float64(x+sc(12)), float64(y+sc(12)), float64(sc(3)), argb(acc, 255))
			}
			pSelectObject.Call(mdc, fv)
			pSetTextColor.Call(mdc, rgb(ink))
			text(mdc, sw[0], rect{x + sc(22), y, w - pad - sc(80), y + sc(24)}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
			pSelectObject.Call(mdc, fn)
			pSetTextColor.Call(mdc, rgb(acc))
			text(mdc, sw[1], rect{x, y, w - pad - sc(12), y + sc(24)}, dtRight|dtSingleLine|dtVCenter)
			y += sc(30)
		}
	}
	var chips []string
	if o.ov.Streak && o.streak > 0 {
		chips = append(chips, fmt.Sprintf("%d day streak", o.streak))
	}
	if o.ov.Post && o.post != "" {
		chips = append(chips, o.post)
	}
	if len(chips) > 0 {
		cx := x
		pSelectObject.Call(mdc, fs)
		for _, c := range chips {
			var r rect
			p, _ := syscall.UTF16PtrFromString(c)
			r.R = 2000
			pDrawText.Call(mdc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x400|dtSingleLine|dtNoPrefix)
			cw := r.R - r.L + sc(20)
			if hasG {
				g.round(float64(cx), float64(y), float64(cw), float64(sc(24)), float64(sc(12)), argb(acc, 45))
			}
			pSetTextColor.Call(mdc, rgb(ink))
			text(mdc, c, rect{cx, y, cx + cw, y + sc(24)}, 1|dtSingleLine|dtVCenter)
			cx += cw + sc(6)
		}
		y += sc(30)
	}
	if ovThrough {
		pSelectObject.Call(mdc, fv)
		pSetTextColor.Call(mdc, rgb(mute))
		text(mdc, "Click-through, Ctrl+Alt+W to move", rect{x, y, w - pad, y + sc(18)}, dtLeft|dtSingleLine|dtVCenter)
	}
	if hasG {
		g.done()
	}
	pSelectObject.Call(mdc, of)
	for _, f := range []uintptr{fb, fs, fn, fv} {
		pDeleteObject.Call(f)
	}
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mdc, 0, 0, 0x00CC0020)
	pSelectObject.Call(mdc, old)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mdc)
}

func ovSavePos(hwnd uintptr) {
	var r rect
	pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	os.WriteFile(posFile(), []byte(fmt.Sprintf("%d %d", r.L, r.T)), 0644)
}

func ovProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case wmPaint:
		ovPaint(hwnd)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmNcHitTest:
		return htCaption // drag anywhere
	case wmExitSizeMove:
		ovSavePos(hwnd)
		return 0
	case wmHotkey:
		ovFlip = !ovFlip
		ovRefresh(hwnd)
		return 0
	case wmTimer:
		ovRefresh(hwnd)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// ovRefresh re-reads the state and shows, hides, restyles or redraws the panel.
func ovRefresh(hwnd uintptr) {
	o := readOverlay()
	if !o.ov.On {
		if ovShown {
			pShowWindow.Call(hwnd, swHide)
			ovShown = false
		}
		ovFlip = false
		return
	}
	through := o.ov.Through != ovFlip
	if through != ovThrough || !ovShown {
		ovThrough = through
		ex, _, _ := pGetWindowLong.Call(hwnd, uintptr(gwlExStyleU()))
		if through {
			ex |= wsExTransparent
		} else {
			ex &^= wsExTransparent
		}
		pSetWindowLong.Call(hwnd, uintptr(gwlExStyleU()), ex)
	}
	op := o.ov.Opacity
	if op <= 0 {
		op = 0.85
	}
	if op < 0.25 {
		op = 0.25
	}
	if op > 1 {
		op = 1
	}
	pSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(op*255), lwaAlpha)
	w, h := ovLayout(o)
	if w != ovW || h != ovH || o.ov.Corners != ovCur.ov.Corners {
		ovW, ovH = w, h
		pSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(w), uintptr(h), swpNoActivate|swpNoZOrder|0x0002 /*NOMOVE*/)
		pref := map[string]uint32{"small": 3, "square": 1}[o.ov.Corners]
		if pref == 0 {
			pref = 2 // DWMWCP_ROUND: smooth Windows 11 corners and shadow
		}
		if r, _, _ := pDwmSet.Call(hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4); r != 0 {
			rgn, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(h+1), uintptr(sc(22)), uintptr(sc(22)))
			pSetWindowRgn.Call(hwnd, rgn, 1)
		}
	}
	ovCur = o
	if !ovShown {
		pShowWindow.Call(hwnd, swShowNA)
		ovShown = true
	}
	pInvalidateRect.Call(hwnd, 0, 0)
}

func gwlExStyleU() uint32 { v := int32(gwlExStyle); return uint32(v) }

// overlayLoop owns the panel's window and message loop for the life of the app.
func overlayLoop() {
	runtime.LockOSThread()
	inst, _, _ := pGetModuleHandle.Call(0)
	cls, _ := syscall.UTF16PtrFromString("WaveFlowGoals")
	cur, _, _ := pLoadCursor.Call(0, 32646) // IDC_SIZEALL
	wc := wndClassEx{WndProc: syscall.NewCallback(ovProc), Instance: inst, Cursor: cur, ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	trayStart(inst)
	if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}
	sw, _, _ := pGetSystemMetrics.Call(0)
	x, y := int32(sw)-int32(330*dpiScale()), int32(80*dpiScale())
	if b, err := os.ReadFile(posFile()); err == nil {
		fmt.Sscanf(string(b), "%d %d", &x, &y)
	}
	title, _ := syscall.UTF16PtrFromString("WaveFlow goals")
	hwnd, _, _ := pCreateWindowEx.Call(wsExLayered|wsExTopmost|wsExToolwindow|wsExNoActivate,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), wsPopup,
		uintptr(x), uintptr(y), uintptr(sc(300)), uintptr(sc(120)), 0, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	ovHwnd = hwnd
	pRegisterHotKey.Call(hwnd, 1, modCtrl|modAlt|modNoRepeat, 'W')
	pSetTimer.Call(hwnd, 1, 1000, 0)
	ovRefresh(hwnd)
	var m msgT
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// overlayResetPos puts the panel back in the top-right corner.
func overlayResetPos() {
	os.Remove(posFile())
	if ovHwnd != 0 {
		sw, _, _ := pGetSystemMetrics.Call(0)
		pSetWindowPos.Call(ovHwnd, 0, uintptr(int32(sw)-int32(330*dpiScale())), uintptr(int32(80*dpiScale())), 0, 0, swpNoActivate|swpNoZOrder|0x0001 /*NOSIZE*/)
	}
}

func ovPaintSmall(mdc uintptr, g gfx, hasG bool, o ovState, w, h int32, ink, mute, acc, ok string) {
	frac := 0.0
	if o.prog[1] > 0 {
		frac = float64(o.prog[0]) / float64(o.prog[1])
	}
	col := acc
	if frac >= 1 {
		col = ok
	}
	left := o.prog[1] - o.prog[0]
	pSetBkMode.Call(mdc, 1)
	fb, fs, ft := font(16, 800), font(12, 600), font(22, 800)
	of, _, _ := pSelectObject.Call(mdc, fb)
	defer func() {
		pSelectObject.Call(mdc, of)
		for _, f := range []uintptr{fb, fs, ft} {
			pDeleteObject.Call(f)
		}
	}()
	timer := o.timer != "" && o.ov.Timer
	if o.ov.Style == "compact" {
		r := float64(sc(18))
		cy := float64(h) / 2
		if hasG {
			g.ring(float64(sc(12))+r, cy, r, float64(sc(5)), frac, argb(ink, 40), argb(col, 255))
		}
		tx := sc(12) + int32(r*2) + sc(10)
		head := "Today"
		if o.prog[1] > 0 {
			head = fmt.Sprintf("%d left", left)
			if left <= 0 {
				head = "All done"
			}
		}
		pSetTextColor.Call(mdc, rgb(ink))
		text(mdc, head, rect{tx, 0, w - sc(12), h/2 + sc(3)}, dtLeft|dtSingleLine|0x8|dtEndEllipsis)
		pSelectObject.Call(mdc, fs)
		pSetTextColor.Call(mdc, rgb(mute))
		sub := o.next
		if o.ov.NoNext || sub == "" {
			sub = fmt.Sprintf("%d of %d uploaded", o.prog[0], o.prog[1])
		}
		re := w - sc(12)
		if timer {
			re = w - sc(96)
		}
		text(mdc, sub, rect{tx, h/2 + sc(2), re, h}, dtLeft|dtSingleLine|dtEndEllipsis)
		if timer {
			pSelectObject.Call(mdc, ft)
			pSetTextColor.Call(mdc, rgb(acc))
			text(mdc, o.timer, rect{0, 0, w - sc(14), h}, dtRight|dtSingleLine|dtVCenter)
		}
		return
	}
	r := float64(sc(62))
	cx := float64(w) / 2
	if hasG {
		g.ring(cx, float64(sc(16))+r, r, float64(sc(12)), frac, argb(ink, 40), argb(col, 255))
	}
	pSelectObject.Call(mdc, ft)
	pSetTextColor.Call(mdc, rgb(ink))
	mid := fmt.Sprintf("%d/%d", o.prog[0], o.prog[1])
	text(mdc, mid, rect{0, sc(16), w, sc(16) + int32(r*2)}, 1|dtSingleLine|dtVCenter)
	y := sc(16) + int32(r*2) + sc(8)
	pSelectObject.Call(mdc, fb)
	head := "uploaded today"
	if o.prog[1] > 0 && left <= 0 {
		head = "All done today"
	}
	text(mdc, head, rect{sc(8), y, w - sc(8), y + sc(24)}, 1|dtSingleLine|dtVCenter|dtEndEllipsis)
	y += sc(26)
	if timer {
		pSelectObject.Call(mdc, ft)
		pSetTextColor.Call(mdc, rgb(acc))
		text(mdc, o.timer, rect{0, y, w, y + sc(28)}, 1|dtSingleLine|dtVCenter)
	}
}
