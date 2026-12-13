package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestLogFatalPanorama(t *testing.T) {
	f, ok := classifyLogLine(`FATAL ERROR: Unable to find child 'healthLines' in layout file 'panorama\layout\hud_health.xml'`, 1)
	if !ok || f.Category != "panorama" || f.Severity != "fatal" || len(f.Resources) != 1 || f.Resources[0] != "panorama/layout/hud_health.vxml_c" {
		t.Fatalf("%+v", f)
	}
}
func TestLogOtherResources(t *testing.T) {
	f, ok := classifyLogLine(`Failed to load models/heroes/body.vmdl_c and materials/test.vmat`, 2)
	if !ok || len(f.Resources) != 2 || f.Resources[0] != "models/heroes/body.vmdl_c" || f.Resources[1] != "materials/test.vmat_c" {
		t.Fatalf("%+v", f)
	}
}
func TestLogCategories(t *testing.T) {
	cases := map[string]string{"DXGI_ERROR_DEVICE_REMOVED": "graphics", "VK_ERROR_DEVICE_LOST": "graphics", "Out of video memory": "memory", "CRC32 mismatch in pak01_dir.vpk": "archive", "Connection timed out": "network", "Access denied opening file": "permissions", "Missing cfg/video.txt": "configuration", "Unhandled exception 0xc0000005": "native_crash", "Fatal error: unknown": "other"}
	for text, cat := range cases {
		f, ok := classifyLogLine(text, 1)
		if !ok || f.Category != cat {
			t.Errorf("%s => %+v, %v", text, f, ok)
		}
	}
}
func TestLogBenign(t *testing.T) {
	for _, line := range []string{"Loaded panorama/layout/foo.xml", "0 errors", "No fatal errors", "No crash", "error count: 0", "Loading crash reporter"} {
		f, ok := classifyLogLine(line, 1)
		if ok {
			t.Errorf("unexpected %+v", f)
		}
	}
}
func TestLogRetainFatal(t *testing.T) {
	text := "Fatal error: initial failure\n" + strings.Repeat("Error: unrelated message\n", maxFindings+5)
	f, n := parseLog(text)
	if len(f) != maxFindings || n != 6 || f[0].Severity != "fatal" || f[0].Line != 1 {
		t.Fatalf("%d %+v %d", len(f), f[0], n)
	}
}
func TestLogBoundedTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "console.log")
	b := append(bytes.Repeat([]byte("a"), int(logLimit)+10), []byte("\nFatal error: last\n")...)
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	text, _, tail, n, e := readLogTail(p)
	if e != nil || !tail || n > logLimit || text != "Fatal error: last\n" {
		t.Fatalf("tail %v, n %d, len %d, %v", tail, n, len(text), e)
	}
}
func TestLogUTF16(t *testing.T) {
	p := filepath.Join(t.TempDir(), "console.log")
	var b bytes.Buffer
	b.Write([]byte{0xff, 0xfe})
	binary.Write(&b, binary.LittleEndian, utf16.Encode([]rune("Fatal error: тест\n")))
	os.WriteFile(p, b.Bytes(), 0600)
	s, _, _, _, e := readLogTail(p)
	if e != nil || s != "Fatal error: тест\n" {
		t.Fatalf("%q %v", s, e)
	}
}
func TestLogRejectBinary(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.log")
	os.WriteFile(p, []byte{0, 1, 2, 0}, 0600)
	if _, _, _, _, e := readLogTail(p); e == nil {
		t.Fatal("binary accepted")
	}
}
func TestLogDiscovery(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	g, d := setup(t)
	p := filepath.Join(citadel(g), "console.log")
	os.WriteFile(p, []byte("test"), 0600)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(p, old, old)
	os.WriteFile(filepath.Join(g, "crash.dmp"), []byte("dump"), 0600)
	os.WriteFile(filepath.Join(d, "mod.log"), []byte("skip"), 0600)
	ds, issues := discoverLogs(g)
	if len(issues) > 0 || len(ds) != 2 || ds[0].Kind != "dump" || ds[1].Path != p {
		t.Fatalf("%+v %v", ds, issues)
	}
}
func TestLogCorrelation(t *testing.T) {
	g, d := setup(t)
	p := filepath.Join(citadel(g), "console.log")
	os.WriteFile(p, []byte("Fatal error: Failed to load panorama/layout/test.xml\n"), 0600)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "test", 0x7fff)
	fixture(t, filepath.Join(d, "pak02_dir.vpk"), 2, "unrelated", 0x7fff)
	os.WriteFile(filepath.Join(d, "pak03_dir.vpk"), []byte("bad"), 0600)
	r, e := analyzeLog(g, p, true)
	if e != nil || len(r.Candidates) != 1 || !strings.HasSuffix(r.Candidates[0].Archive, "pak01_dir.vpk") || r.IndexesRead != 2 || len(r.ScanErrors) != 1 {
		t.Fatalf("%+v %v", r, e)
	}
	if !regular(filepath.Join(d, "pak01_dir.vpk")) || exists(backup(g)) {
		t.Fatal("modified files")
	}
}
func TestLogTargetLimit(t *testing.T) {
	f := LogFinding{}
	for i := 0; i < maxTargets+3; i++ {
		f.Resources = append(f.Resources, strings.Repeat("a", i+1))
	}
	a, n := collectTargets([]LogFinding{f, f})
	if len(a) != maxTargets || n != 3 {
		t.Fatalf("%d %d", len(a), n)
	}
}
func TestLogEvidence(t *testing.T) {
	s := safeEvidence("\x1b[31m\u202eError\x07")
	if strings.ContainsAny(s, "\x1b\u202e\x07") {
		t.Fatalf("unsafe %q", s)
	}
}
func TestLogRejectDump(t *testing.T) {
	g, _ := setup(t)
	p := filepath.Join(g, "crash.dmp")
	os.WriteFile(p, []byte("text"), 0600)
	if _, e := analyzeLog(g, p, true); e == nil {
		t.Fatal("dump accepted")
	}
}
