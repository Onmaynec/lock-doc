//go:build windows

package main

import (
	"testing"
	"unsafe"
)

func TestConsoleRecordABI(t *testing.T) {
	var r consoleInputRecord
	if unsafe.Sizeof(r)!=20 || unsafe.Offsetof(r.Down)!=4 || unsafe.Offsetof(r.VirtualKey)!=10 ||
		unsafe.Offsetof(r.Control)!=16 || unsafe.Sizeof(consoleScreenInfo{})!=22 {
		t.Fatal("unexpected Win32 record layout")
	}
}
func TestConsoleKeyDecode(t *testing.T) {
	for vk,want := range map[uint16]menuKey{0x26:keyUp,0x28:keyDown,0x25:keyLeft,0x27:keyRight,0x09:keyRight,0x24:keyHome,0x23:keyEnd,0x0d:keyEnter,0x1b:keyEscape,0x71:keyText,0x41:keyNone} {
		if got:=decodeConsoleKey(consoleInputRecord{Type:1,Down:1,VirtualKey:vk}); got!=want {
			t.Fatalf("vk %x got %d want %d",vk,got,want)
		}
	}
	for _,r:=range []consoleInputRecord{{Type:1,Down:0,VirtualKey:0x0d},{Type:2,Down:1,VirtualKey:0x0d},{Type:1,Down:1,VirtualKey:0x0d,Control:8}} {
		if decodeConsoleKey(r)!=keyNone {
			t.Fatal(r)
		}
	}
}
