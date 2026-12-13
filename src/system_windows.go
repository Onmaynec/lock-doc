//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// Fixed local CIM queries: no user text is executed, no account or machine names requested.
const hostScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$r = @{ OS='Windows'; Build=''; CPU=''; LogicalCPUs=0; MemoryTotal=0; MemoryFree=0; PagefileKnown=$false; PagefileMiB=0; GPUs=@(); Errors=@() }
try {
  $o = Get-CimInstance -ClassName Win32_OperatingSystem -OperationTimeoutSec 5
  $r.OS = [string]$o.Caption
  $r.Build = [string]$o.BuildNumber
  $r.MemoryTotal = [uint64]$o.TotalVisibleMemorySize * 1024
  $r.MemoryFree = [uint64]$o.FreePhysicalMemory * 1024
} catch { $r.Errors += 'Windows/RAM: CIM query failed' }
try {
  $p = @(Get-CimInstance -ClassName Win32_Processor -OperationTimeoutSec 5)
  $r.CPU = (($p | ForEach-Object { [string]$_.Name }) -join '; ')
  $r.LogicalCPUs = [int](($p | Measure-Object -Property NumberOfLogicalProcessors -Sum).Sum)
} catch { $r.Errors += 'CPU: CIM query failed' }
try {
  $r.GPUs = @(Get-CimInstance -ClassName Win32_VideoController -OperationTimeoutSec 5 | ForEach-Object {
    @{ Name=[string]$_.Name; DriverVersion=[string]$_.DriverVersion }
  })
} catch { $r.Errors += 'GPU: CIM query failed' }
try {
  $p = @(Get-CimInstance -ClassName Win32_PageFileUsage -OperationTimeoutSec 5)
  $r.PagefileMiB = [uint64](($p | Measure-Object -Property AllocatedBaseSize -Sum).Sum)
  $r.PagefileKnown = $true
} catch { $r.Errors += 'Pagefile: CIM query failed' }
$r | ConvertTo-Json -Depth 4 -Compress
`

func encodedPS(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func probeHost(g string) (HostInfo, DiskInfo) {
	h := HostInfo{OS: "Windows", LogicalCPUs: runtime.NumCPU()}
	d := diskSpace(g)
	root := os.Getenv("SystemRoot")
	if !filepath.IsAbs(root) {
		h.Errors = append(h.Errors, "SystemRoot недоступен.")
		return h, d
	}
	ps := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodedPS(hostScript)).Output()
	if err != nil {
		h.Errors = append(h.Errors, "Опрос CIM не завершился успешно (PowerShell недоступен, ошибка или тайм-аут).")
		return h, d
	}
	var result HostInfo
	if len(b) > 1<<20 || json.Unmarshal(b, &result) != nil {
		h.Errors = append(h.Errors, "Некорректный результат CIM.")
		return h, d
	}
	if result.LogicalCPUs <= 0 {
		result.LogicalCPUs = runtime.NumCPU()
	}
	return result, d
}

func diskSpace(path string) DiskInfo {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return DiskInfo{}
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	var free, total, totalFree uint64
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&totalFree)))
	runtime.KeepAlive(p)
	if r == 0 {
		return DiskInfo{}
	}
	return DiskInfo{Known: true, Free: free, Total: total}
}
