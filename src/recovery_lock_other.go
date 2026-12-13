//go:build !windows && !linux

package main

import (
	"errors"
	"os"
)

func lockRecoveryFile(f *os.File) error {
	return errors.New("операции восстановления поддерживаются только в Windows и Linux")
}
