package main

import (
	"os"
	"syscall"
	"unsafe"
)

func initConsole() {
	if os.Getenv("NO_COLOR") != "" {
		return
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	get := k.NewProc("GetConsoleMode")
	set := k.NewProc("SetConsoleMode")
	var m uint32
	h := os.Stdout.Fd()
	r, _, _ := get.Call(h, uintptr(unsafe.Pointer(&m)))
	if r != 0 {
		r, _, _ = set.Call(h, uintptr(m|4))
		colorful = r != 0
	}
}
