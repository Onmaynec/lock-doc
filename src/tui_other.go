//go:build !windows

package main

func interactiveMenu(g string, cursor *menuCursor) (string, bool) {
	return "", false
}
