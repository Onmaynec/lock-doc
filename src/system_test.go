package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkLevel(checks []SystemCheck, id, level string) bool {
	for _, c := range checks {
		if c.ID == id && c.Level == level {
			return true
		}
	}
	return false
}
func TestSystemLowResources(t *testing.T) {
	h := HostInfo{MemoryTotal: 16*gib, MemoryFree: gib, PagefileKnown: true, GPUs: []GPUInfo{{Name: "Microsoft Basic Display Adapter"}}}
	c := evaluateSystem(h, DiskInfo{Known: true, Free: gib}, nil, false)
	for _, id := range []string{"memory", "pagefile", "disk", "gpu-basic"} {
		if !checkLevel(c, id, "warning") {
			t.Fatalf("missing warning %s: %+v", id, c)
		}
	}
}
func TestSystemUnknown(t *testing.T) {
	c := evaluateSystem(HostInfo{}, DiskInfo{}, nil, false)
	for _, id := range []string{"memory", "pagefile", "disk", "gpu", "launch"} {
		if !checkLevel(c, id, "unknown") {
			t.Fatalf("missing unknown %s: %+v", id, c)
		}
	}
}
func TestSystemLaunchFlags(t *testing.T) {
	f := recognizedLaunchFlags(`-DX11 -vulkan -dx11 "-windowed" -fullscreen -insecure +password private-value`)
	if strings.Contains(strings.Join(f, " "), "private") || len(f) != 5 {
		t.Fatal(f)
	}
	c := evaluateSystem(HostInfo{}, DiskInfo{}, f, true)
	for _, id := range []string{"launch-renderer", "launch-window", "launch-insecure"} {
		if !checkLevel(c, id, "warning") {
			t.Fatalf("missing %s: %+v", id, c)
		}
	}
}
func TestSystemGameConfig(t *testing.T) {
	g, _ := setup(t)
	c := inspectGameConfig(g)
	if !checkLevel(c, "base-vpk", "warning") || !checkLevel(c, "cfg", "unknown") {
		t.Fatal(c)
	}
	if err := os.MkdirAll(filepath.Join(citadel(g), "cfg"), 0700); err != nil {
		t.Fatal(err)
	}
	fixture(t, filepath.Join(citadel(g), "pak01_dir.vpk"), 2, "base", 0x7fff)
	if err := os.MkdirAll(backup(g), 0700); err != nil {
		t.Fatal(err)
	}
	c = inspectGameConfig(g)
	if !checkLevel(c, "recovery", "warning") || !checkLevel(c, "base-vpk", "info") || !checkLevel(c, "cfg", "info") {
		t.Fatal(c)
	}
}
func TestSystemReportNoOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "system.json")
	r := SystemReport{Version: version, LaunchFlags: recognizedLaunchFlags("+password secret -vulkan")}
	if err := saveJSON(p, r); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || strings.Contains(string(b), "secret") {
		t.Fatalf("%v %s", err, b)
	}
	if err := saveJSON(p, r); err == nil {
		t.Fatal("overwrite")
	}
}
func TestSystemNormalResources(t *testing.T) {
	h := HostInfo{MemoryTotal: 16*gib, MemoryFree: 8*gib, PagefileKnown: true, PagefileMiB: 4096, GPUs: []GPUInfo{{Name: "GPU", DriverVersion: "1"}}}
	c := evaluateSystem(h, DiskInfo{Known: true, Free: 50*gib}, []string{"-vulkan"}, true)
	for _, x := range c {
		if x.Level != "info" {
			t.Fatal(x)
		}
	}
}
