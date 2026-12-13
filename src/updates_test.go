package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateCaptureAndCompare(t *testing.T) {
	g, d := setup(t)
	base := filepath.Join(citadel(g), "pak01_dir.vpk")
	mod := filepath.Join(d, "pak01_dir.vpk")
	fixture(t, base, 1, "old", 0x7fff)
	fixture(t, mod, 1, "old", 0x7fff)
	a, e := captureSnapshot(g)
	if e != nil || len(a.Errors) != 0 || len(a.Mods) != 1 || len(a.Base) != 1 {
		t.Fatalf("%+v %v", a, e)
	}
	fixture(t, base, 1, "new", 0x7fff)
	fixture(t, filepath.Join(d, "pak02_dir.vpk"), 1, "new", 0x7fff)
	b, e := captureSnapshot(g)
	if e != nil {
		t.Fatal(e)
	}
	r := compareSnapshots(a, b)
	if len(r.Findings) != 2 || len(r.Added) != 1 || len(r.Modified) != 0 {
		t.Fatalf("%+v", r)
	}
}
func TestUpdateHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	os.WriteFile(p, []byte("abc"), 0600)
	h, n, e := fileDigest(p)
	if e != nil || n != 3 || h != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("%s %d %v", h, n, e)
	}
}
func TestUpdatePartial(t *testing.T) {
	a := Snapshot{Base: map[string][]string{"x": {"1"}}}
	b := Snapshot{Mods: map[string]ModState{"p": {Resources: []string{"x"}}}, Errors: []string{"unreadable"}}
	r := compareSnapshots(a, b)
	if len(r.Findings) != 0 || len(r.Warnings) == 0 {
		t.Fatalf("%+v", r)
	}
}
func TestUpdateRoundtrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	s := Snapshot{Schema: 1, Mods: map[string]ModState{}, Base: map[string][]string{}}
	if e := saveJSON(p, s); e != nil {
		t.Fatal(e)
	}
	if _, e := loadSnapshot(p); e != nil {
		t.Fatal(e)
	}
	if e := saveJSON(p, s); e == nil {
		t.Fatal("overwrite")
	}
}
func TestUpdateRecovery(t *testing.T) {
	g, _ := setup(t)
	os.MkdirAll(backup(g), 0700)
	if _, e := captureSnapshot(g); e == nil {
		t.Fatal("accepted active recovery")
	}
}
func TestUpdateDiff(t *testing.T) {
	a := Snapshot{Mods: map[string]ModState{"gone": {}, "modified": {SHA256: "a"}}, Base: map[string][]string{"x": {"1"}}}
	b := Snapshot{Mods: map[string]ModState{"modified": {SHA256: "b", Resources: []string{"x"}}}, Base: map[string][]string{"x": {"2"}}}
	r := compareSnapshots(a, b)
	if len(r.Modified) != 1 || len(r.Removed) != 1 || len(r.Findings) != 1 || r.Findings[0].Change != "changed" {
		t.Fatalf("%+v", r)
	}
}
