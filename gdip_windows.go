//go:build windows

package main

import (
	"math"
	"syscall"
	"unsafe"
)

var (
	gp             = syscall.NewLazyDLL("gdiplus.dll")
	pGpStartup     = gp.NewProc("GdiplusStartup")
	pGpFromHDC     = gp.NewProc("GdipCreateFromHDC")
	pGpDelGraphics = gp.NewProc("GdipDeleteGraphics")
	pGpSmooth      = gp.NewProc("GdipSetSmoothingMode")
	pGpBrush       = gp.NewProc("GdipCreateSolidFill")
	pGpDelBrush    = gp.NewProc("GdipDeleteBrush")
	pGpPath        = gp.NewProc("GdipCreatePath")
	pGpDelPath     = gp.NewProc("GdipDeletePath")
	pGpArc         = gp.NewProc("GdipAddPathArc")
	pGpClose       = gp.NewProc("GdipClosePathFigure")
	pGpFillPath    = gp.NewProc("GdipFillPath")
	pGpPen         = gp.NewProc("GdipCreatePen1")
	pGpDelPen      = gp.NewProc("GdipDeletePen")
	pGpCaps        = gp.NewProc("GdipSetPenLineCap197819")
	pGpDrawArc     = gp.NewProc("GdipDrawArc")
	pGpFillEllipse = gp.NewProc("GdipFillEllipse")
	gpReady        bool
)

func gpInit() bool {
	if gpReady {
		return true
	}
	if gp.Load() != nil {
		return false
	}
	in := struct {
		Version  uint32
		Callback uintptr
		NoThread int32
		NoCodecs int32
	}{Version: 1}
	var tok uintptr
	r, _, _ := pGpStartup.Call(uintptr(unsafe.Pointer(&tok)), uintptr(unsafe.Pointer(&in)), 0)
	gpReady = r == 0
	return gpReady
}

func f32(v float64) uintptr { return uintptr(math.Float32bits(float32(v))) }

// argb turns "#rrggbb" plus an alpha into GDI+'s 0xAARRGGBB.
func argb(hex string, a uint32) uint32 {
	c := uint32(rgb(hex)) // 0x00BBGGRR
	return a<<24 | (c&255)<<16 | (c>>8&255)<<8 | c>>16&255
}

type gfx struct{ g uintptr }

func newGfx(dc uintptr) (gfx, bool) {
	if !gpInit() {
		return gfx{}, false
	}
	var g uintptr
	if r, _, _ := pGpFromHDC.Call(dc, uintptr(unsafe.Pointer(&g))); r != 0 {
		return gfx{}, false
	}
	pGpSmooth.Call(g, 4)
	return gfx{g}, true
}

func (x gfx) done() { pGpDelGraphics.Call(x.g) }

func (x gfx) round(l, t, w, h, r float64, c uint32) {
	var path, br uintptr
	pGpPath.Call(0, uintptr(unsafe.Pointer(&path)))
	d := r * 2
	if d > h {
		d = h
	}
	if d > w {
		d = w
	}
	pGpArc.Call(path, f32(l), f32(t), f32(d), f32(d), f32(180), f32(90))
	pGpArc.Call(path, f32(l+w-d), f32(t), f32(d), f32(d), f32(270), f32(90))
	pGpArc.Call(path, f32(l+w-d), f32(t+h-d), f32(d), f32(d), f32(0), f32(90))
	pGpArc.Call(path, f32(l), f32(t+h-d), f32(d), f32(d), f32(90), f32(90))
	pGpClose.Call(path)
	pGpBrush.Call(uintptr(c), uintptr(unsafe.Pointer(&br)))
	pGpFillPath.Call(x.g, br, path)
	pGpDelBrush.Call(br)
	pGpDelPath.Call(path)
}

func (x gfx) ring(cx, cy, r, width, frac float64, track, fill uint32) {
	for i, c := range []uint32{track, fill} {
		sweep := 360.0
		if i == 1 {
			sweep = 360 * frac
			if sweep <= 0 {
				return
			}
		}
		var pen uintptr
		pGpPen.Call(uintptr(c), f32(width), 2, uintptr(unsafe.Pointer(&pen)))
		pGpCaps.Call(pen, 2, 2, 0)
		pGpDrawArc.Call(x.g, pen, f32(cx-r), f32(cy-r), f32(r*2), f32(r*2), f32(-90), f32(sweep))
		pGpDelPen.Call(pen)
	}
}

func (x gfx) dot(cx, cy, r float64, c uint32) {
	var br uintptr
	pGpBrush.Call(uintptr(c), uintptr(unsafe.Pointer(&br)))
	pGpFillEllipse.Call(x.g, br, f32(cx-r), f32(cy-r), f32(r*2), f32(r*2))
	pGpDelBrush.Call(br)
}
