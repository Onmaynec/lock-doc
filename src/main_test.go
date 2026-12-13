package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, p string, version uint32, name string, archive uint16) {
	t.Helper()
	var tree bytes.Buffer
	tree.WriteString("vxml_c\x00panorama/layout\x00" + name + "\x00")
	for _, v := range []any{uint32(0), uint16(2), archive, uint32(0), uint32(0), uint16(0xffff)} {
		if e := binary.Write(&tree, binary.LittleEndian, v); e != nil {
			t.Fatal(e)
		}
	}
	tree.Write([]byte{1, 2, 0, 0, 0})
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint32{0x55aa1234, version, uint32(tree.Len())})
	if version == 2 {
		b.Write(make([]byte, 16))
	}
	b.Write(tree.Bytes())
	if e := os.WriteFile(p, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
}
func setup(t *testing.T) (string, string) {
	t.Helper()
	// Match selectGame: Windows TempDir may contain an 8.3 alias (RUNNER~1).
	// Keep the production checks against symlinks and junctions intact.
	g, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := filepath.Join(citadel(g), "addons")
	if e := os.MkdirAll(d, 0700); e != nil {
		t.Fatal(e)
	}
	return g, d
}
func TestParseVPK(t *testing.T) {
	for _, v := range []uint32{1, 2} {
		p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
		fixture(t, p, v, "hud_health", 0x7fff)
		e, err := readVPK(p)
		if err != nil || len(e) != 1 || e[0].Path != "panorama/layout/hud_health.vxml_c" {
			t.Fatalf("%+v %v", e, err)
		}
	}
}
func TestTarget(t *testing.T) {
	s := targetFrom(`FATAL ERROR: Unable to find child 'healthLines' in layout file 'panorama\layout\hud_health.xml'`)
	if s != "panorama/layout/hud_health.vxml_c" || !matches(s, s) || matches("panorama/layout/hud_health_other.vxml_c", s) {
		t.Fatal(s)
	}
}
func TestCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.vpk")
	os.WriteFile(p, []byte{1, 2, 3}, 0600)
	if _, e := readVPK(p); e == nil {
		t.Fatal("accepted corrupt VPK")
	}
}
func TestScan(t *testing.T) {
	g, d := setup(t)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "hud_health", 0x7fff)
	fixture(t, filepath.Join(d, "pak02_dir.vpk"), 1, "other", 0x7fff)
	os.WriteFile(filepath.Join(d, "pak03_dir.vpk"), []byte("bad"), 0600)
	r := scan(g, "hud_health")
	if len(r.Hits) != 1 || r.Scanned != 2 || len(r.Errors) != 1 {
		t.Fatalf("%+v", r)
	}
}
func TestStageRestore(t *testing.T) {
	g, d := setup(t)
	names := []string{"pak01_dir.vpk", "pak02_dir.vpk", "pak02_000.vpk", "pak03_dir.vpk", "pak03_000.vpk"}
	for _, n := range names {
		os.WriteFile(filepath.Join(d, n), []byte(n), 0600)
	}
	j, e := plan(g, d, []string{filepath.Join(d, names[1])})
	if e != nil {
		t.Fatal(e)
	}
	if e = stage(g, j); e != nil {
		t.Fatal(e)
	}
	if exists(filepath.Join(d, "pak03_dir.vpk")) {
		t.Fatal("gap not compacted")
	}
	b, _ := os.ReadFile(filepath.Join(d, "pak02_000.vpk"))
	if string(b) != "pak03_000.vpk" {
		t.Fatal(string(b))
	}
	if e = restore(g); e != nil {
		t.Fatal(e)
	}
	for _, n := range names {
		b, e := os.ReadFile(filepath.Join(d, n))
		if e != nil || string(b) != n {
			t.Fatalf("%s: %s %v", n, b, e)
		}
	}
	if exists(backup(g)) {
		t.Fatal("backup not cleared")
	}
}
func TestGapRefusal(t *testing.T) {
	g, d := setup(t)
	p := filepath.Join(d, "pak02_dir.vpk")
	os.WriteFile(p, []byte("x"), 0600)
	if _, e := plan(g, d, []string{p}); e == nil {
		t.Fatal("gap accepted")
	}
}
func TestInterruptedStage(t *testing.T) {
	g, d := setup(t)
	p := filepath.Join(d, "pak01_dir.vpk")
	os.WriteFile(p, []byte("x"), 0600)
	j, e := plan(g, d, []string{p})
	if e != nil {
		t.Fatal(e)
	}
	b := backup(g)
	os.Mkdir(b, 0700)
	writeJournal(b, j)
	os.Rename(p, filepath.Join(b, filepath.Base(p)))
	if e = restore(g); e != nil || !exists(p) {
		t.Fatalf("%v", e)
	}
}
func TestRestoreConflict(t *testing.T) {
	g, d := setup(t)
	p := filepath.Join(d, "pak01_dir.vpk")
	q := filepath.Join(d, "pak02_dir.vpk")
	os.WriteFile(p, []byte("one"), 0600)
	os.WriteFile(q, []byte("two"), 0600)
	j, _ := plan(g, d, []string{p})
	if e := stage(g, j); e != nil {
		t.Fatal(e)
	}
	os.Remove(p)
	os.WriteFile(p, []byte("new"), 0600)
	if e := restore(g); e == nil || !strings.Contains(e.Error(), "изменён") {
		t.Fatalf("%v", e)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "new" || !exists(filepath.Join(backup(g), "pak01_dir.vpk")) {
		t.Fatal("data lost")
	}
}
func TestMissingShard(t *testing.T) {
	g, d := setup(t)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "hud_health", 3)
	r := scan(g, "hud_health")
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0], "pak01_003.vpk") {
		t.Fatalf("%+v", r)
	}
}
func TestDefaultAll(t *testing.T) {
	if targetFrom("") != "all" {
		t.Fatal("default not universal")
	}
	g, d := setup(t)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "other", 0x7fff)
	r := scan(g, targetFrom(""))
	if r.Total != 1 || len(r.Hits) != 1 {
		t.Fatalf("%+v", r)
	}
}
func TestGenericTarget(t *testing.T) {
	s := targetFrom(`Error loading 'models\hero\body.vmdl'`)
	if s != "models/hero/body.vmdl_c" || !matches(s, s) {
		t.Fatal(s)
	}
}
func TestCollisions(t *testing.T) {
	g, d := setup(t)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "other", 0x7fff)
	fixture(t, filepath.Join(d, "pak02_dir.vpk"), 2, "other", 0x7fff)
	p := filepath.Join(d, "profile")
	os.Mkdir(p, 0700)
	fixture(t, filepath.Join(p, "pak01_dir.vpk"), 2, "other", 0x7fff)
	r := scan(g, "all")
	if len(r.Collisions) != 1 || len(r.Collisions[0].Files) != 2 {
		t.Fatalf("%+v", r)
	}
}
func TestOptInGapRestore(t *testing.T) {
	g, d := setup(t)
	for _, n := range []string{"pak01_dir.vpk", "pak09_dir.vpk", "pak09_000.vpk"} {
		os.WriteFile(filepath.Join(d, n), []byte(n), 0600)
	}
	j, e := planWithGaps(g, d, nil, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = stage(g, j); e != nil {
		t.Fatal(e)
	}
	if !exists(filepath.Join(d, "pak02_000.vpk")) {
		t.Fatal("not compacted")
	}
	if e = restore(g); e != nil {
		t.Fatal(e)
	}
	if !exists(filepath.Join(d, "pak09_000.vpk")) || exists(filepath.Join(d, "pak02_000.vpk")) {
		t.Fatal("not restored")
	}
}
func TestComplement(t *testing.T) {
	a := []string{"a", "b", "c"}
	r := complement(a, []string{"b"})
	if strings.Join(r, ",") != "a,c" {
		t.Fatal(r)
	}
}
func TestAllDisabledRestore(t *testing.T) {
	g, d := setup(t)
	p := filepath.Join(d, "pak01_dir.vpk")
	os.WriteFile(p, []byte("x"), 0600)
	j, e := plan(g, d, []string{p})
	if e != nil {
		t.Fatal(e)
	}
	if e = stage(g, j); e != nil || exists(p) {
		t.Fatal(e)
	}
	if e = restore(g); e != nil || !exists(p) {
		t.Fatal(e)
	}
}

func TestSelectGameCanonicalRoot(t *testing.T) {
	raw := t.TempDir()
	for _, name := range []string{
		filepath.Join("game", "citadel", "gameinfo.gi"),
		filepath.Join("game", "bin", "win64", "deadlock.exe"),
	} {
		p := filepath.Join(raw, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := selectGame(raw)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(raw)
	if err != nil || g != want {
		t.Fatalf("canonical root = %q, want %q (%v)", g, want, err)
	}
	d := filepath.Join(citadel(g), "addons")
	if err := os.MkdirAll(d, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(d, "pak01_dir.vpk")
	fixture(t, p, 2, "test", 0x7fff)
	if _, err := plan(g, d, []string{p}); err != nil {
		t.Fatal(err)
	}
}
