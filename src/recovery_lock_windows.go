//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func lockRecoveryFile(f *os.File) error {
	var ov syscall.Overlapped
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	// LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY; one byte from 0.
	r, _, err := proc.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	runtime.KeepAlive(&ov)
	runtime.KeepAlive(f)
	if r == 0 {
		return fmt.Errorf("не удалось получить блокировку восстановления (возможна другая копия): %w",err)
	}
	return nil
}
