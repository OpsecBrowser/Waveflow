//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

type notifyIconData struct {
	Size        uint32
	Wnd         uintptr
	ID          uint32
	Flags       uint32
	CallbackMsg uint32
	Icon        uintptr
	Tip         [128]uint16
	State       uint32
	StateMask   uint32
	Info        [256]uint16
	Version     uint32
	InfoTitle   [64]uint16
	InfoFlags   uint32
	Guid        [16]byte
	BalloonIcon uintptr
}

var (
	s32            = syscall.NewLazyDLL("shell32.dll")
	pShellNotify   = s32.NewProc("Shell_NotifyIconW")
	pLoadImage     = u32.NewProc("LoadImageW")
	pCreatePopup   = u32.NewProc("CreatePopupMenu")
	pAppendMenu    = u32.NewProc("AppendMenuW")
	pTrackPopup    = u32.NewProc("TrackPopupMenu")
	pDestroyMenu   = u32.NewProc("DestroyMenu")
	pGetCursorPos  = u32.NewProc("GetCursorPos")
	pSetForeground = u32.NewProc("SetForegroundWindow")
	pRegWindowMsg  = u32.NewProc("RegisterWindowMessageW")
	trayData       notifyIconData
	trayCreated    uintptr
	trayHinted     bool
)

const trayMsg = 0x8001

func trayProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch {
	case msg == trayMsg:
		switch uint32(lp) {
		case 0x0202, 0x0203: // left click / double click
			requestShow()
		case 0x0205: // right click
			trayMenu(hwnd)
		}
		return 0
	case trayCreated != 0 && uintptr(msg) == trayCreated:
		pShellNotify.Call(0, uintptr(unsafe.Pointer(&trayData)))
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func trayMenu(hwnd uintptr) {
	m, _, _ := pCreatePopup.Call()
	open, _ := syscall.UTF16PtrFromString("Open WaveFlow")
	quit, _ := syscall.UTF16PtrFromString("Quit WaveFlow")
	pAppendMenu.Call(m, 0, 1, uintptr(unsafe.Pointer(open)))
	pAppendMenu.Call(m, 0x800, 0, 0)
	pAppendMenu.Call(m, 0, 2, uintptr(unsafe.Pointer(quit)))
	var pt [2]int32
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForeground.Call(hwnd)
	id, _, _ := pTrackPopup.Call(m, 0x0100|0x0020, uintptr(pt[0]), uintptr(pt[1]), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	switch id {
	case 1:
		requestShow()
	case 2:
		pShellNotify.Call(2, uintptr(unsafe.Pointer(&trayData)))
		os.Exit(0)
	}
}

func trayStart(inst uintptr) {
	cls, _ := syscall.UTF16PtrFromString("WaveFlowTray")
	wc := wndClassEx{WndProc: syscall.NewCallback(trayProc), Instance: inst, ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	tc, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	trayCreated, _, _ = pRegWindowMsg.Call(uintptr(unsafe.Pointer(tc)))
	trayData.Size = uint32(unsafe.Sizeof(trayData))
	trayData.Wnd = hwnd
	trayData.ID = 1
	trayData.Flags = 0x1 | 0x2 | 0x4 // message, icon, tip
	trayData.CallbackMsg = trayMsg
	trayData.Icon, _, _ = pLoadImage.Call(inst, 1, 1, 0, 0, 0x40) // IMAGE_ICON, LR_DEFAULTSIZE
	copy(trayData.Tip[:], syscall.StringToUTF16("WaveFlow"))
	pShellNotify.Call(0, uintptr(unsafe.Pointer(&trayData)))
}

// trayHint tells the user once per run where WaveFlow went after closing the window.
func trayHint() {
	if trayHinted || trayData.Wnd == 0 {
		return
	}
	trayHinted = true
	d := trayData
	d.Flags = 0x10 // NIF_INFO
	copy(d.InfoTitle[:], syscall.StringToUTF16("WaveFlow is still running"))
	copy(d.Info[:], syscall.StringToUTF16("Reminders and the floating goal window keep going. Click the WaveFlow icon in your hidden icons to open it again."))
	d.InfoFlags = 0x4 | 0x10 // NIIF_USER, NIIF_NOSOUND
	d.BalloonIcon = trayData.Icon
	pShellNotify.Call(1, uintptr(unsafe.Pointer(&d)))
}
