//go:build !windows

package main

func probeHost(g string) (HostInfo, DiskInfo) {
	return unsupportedHost(), DiskInfo{}
}
