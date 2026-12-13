//go:build !windows

package main

import "os"

func initConsole() {
	s, e := os.Stdout.Stat()
	colorful = e == nil && s.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}
