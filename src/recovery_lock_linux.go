//go:build linux

package main

import (
	"fmt"
	"os"
	"syscall"
)

func lockRecoveryFile(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("не удалось получить блокировку восстановления: %w",err)
	}
	return nil
}
