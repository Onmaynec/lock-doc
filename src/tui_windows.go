//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	tuiKernel = syscall.NewLazyDLL("kernel32.dll")
	tuiGetMode = tuiKernel.NewProc("GetConsoleMode")
	tuiReadInput = tuiKernel.NewProc("ReadConsoleInputW")
	tuiGetScreen = tuiKernel.NewProc("GetConsoleScreenBufferInfo")
)

// Win32 INPUT_RECORD: 2-byte type, 2-byte alignment, 16-byte union.
// KEY_EVENT_RECORD uses a 32-bit BOOL, then three WORDs, a WCHAR and DWORD.
type consoleInputRecord struct {
	Type uint16
	Pad uint16
	Down int32
	Repeat uint16
	VirtualKey uint16
	Scan uint16
	Char uint16
	Control uint32
}
type consoleCoord struct { X,Y int16 }
type consoleRect struct { Left,Top,Right,Bottom int16 }
type consoleScreenInfo struct {
	Size, Cursor consoleCoord
	Attributes uint16
	Window consoleRect
	Maximum consoleCoord
}

func decodeConsoleKey(r consoleInputRecord) menuKey {
	if r.Type != 1 || r.Down == 0 || r.Control & 0x0f != 0 {
		return keyNone
	}
	switch r.VirtualKey {
	case 0x26: return keyUp
	case 0x28: return keyDown
	case 0x25: return keyLeft
	case 0x27, 0x09: return keyRight
	case 0x24: return keyHome
	case 0x23: return keyEnd
	case 0x0d: return keyEnter
	case 0x1b: return keyEscape
	case 0x71: return keyText
	}
	return keyNone
}
func consoleSize() (int,int,bool) {
	var s consoleScreenInfo
	r,_,_ := tuiGetScreen.Call(os.Stdout.Fd(),uintptr(unsafe.Pointer(&s)))
	if r == 0 {
		return 0,0,false
	}
	return int(s.Window.Right)-int(s.Window.Left)+1,int(s.Window.Bottom)-int(s.Window.Top)+1,true
}
func consoleMenuAvailable() bool {
	if !colorful || stdin.Buffered() != 0 {
		return false
	}
	var mode uint32
	r,_,_ := tuiGetMode.Call(os.Stdin.Fd(),uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return false
	}
	w,h,ok := consoleSize()
	return ok && w >= 60 && h >= 17
}
func readMenuKey() (menuKey,error) {
	for {
		var record consoleInputRecord
		var n uint32
		r,_,err := tuiReadInput.Call(os.Stdin.Fd(),uintptr(unsafe.Pointer(&record)),1,uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			return keyNone,fmt.Errorf("ReadConsoleInputW: %w",err)
		}
		if n == 1 {
			if key := decodeConsoleKey(record); key != keyNone {
				return key,nil
			}
		}
	}
}

// No input mode change, alternate screen, hidden cursor or background reader.
// F2 and unavailable consoles return to the original buffered numeric prompt.
func interactiveMenu(g string, cursor *menuCursor) (string,bool) {
	if !consoleMenuAvailable() {
		return "",false
	}
	for {
		w,h,ok := consoleSize()
		if !ok || w < 60 || h < 17 {
			return "",false
		}
		if _,err := fmt.Print("\x1b[2J\x1b[H"+renderDashboard(g,exists(backup(g)),*cursor,w)); err != nil {
			return "",false
		}
		key,err := readMenuKey()
		if err != nil {
			return "",false
		}
		switch key {
		case keyText:
			return "",false
		case keyEscape:
			return "0",true
		case keyEnter:
			a := cursor.action()
			fmt.Printf("\n  Выбрано: [%s] %s\n",a.ID,a.Title)
			return a.ID,true
		default:
			*cursor = cursor.move(key)
		}
	}
}
