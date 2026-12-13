package main

import (
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func makePayload(t *testing.T, p string, data string) {
	t.Helper()
	b := []byte(data)
	payloadFixture(t, p, 2, 0x7fff, 0, nil, b, crc32.ChecksumIEEE(b), uint32(len(b)))
}
func TestConflictIdentical(t *testing.T) {
	g, d := setup(t)
	makePayload(t, filepath.Join(d, "pak01_dir.vpk"), "abc")
	makePayload(t, filepath.Join(d, "pak02_dir.vpk"), "abc")
	for _, deep := range []bool{false, true} {
		r := conflictScan(g, deep)
		want := "likely_identical"
		if deep {
			want = "identical"
		}
		if len(r.Conflicts) != 1 || r.Conflicts[0].Kind != want {
			t.Fatalf("%+v", r)
		}
	}
}
func TestConflictDifferent(t *testing.T) {
	g, d := setup(t)
	makePayload(t, filepath.Join(d, "pak01_dir.vpk"), "abc")
	makePayload(t, filepath.Join(d, "pak02_dir.vpk"), "def")
	r := conflictScan(g, true)
	if len(r.Conflicts) != 1 || r.Conflicts[0].Kind != "different" {
		t.Fatal(r)
	}
}
func TestConflictBadCRC(t *testing.T) {
	g, d := setup(t)
	makePayload(t, filepath.Join(d, "pak01_dir.vpk"), "abc")
	payloadFixture(t, filepath.Join(d, "pak02_dir.vpk"), 2, 0x7fff, 0, nil, []byte("def"), 0, 3)
	r := conflictScan(g, true)
	if len(r.Conflicts) != 1 || r.Conflicts[0].Kind != "unknown" {
		t.Fatal(r)
	}
}
func TestConflictSeparateProfiles(t *testing.T) {
	g, d := setup(t)
	makePayload(t, filepath.Join(d, "pak01_dir.vpk"), "abc")
	p := filepath.Join(d, "profile")
	os.Mkdir(p, 0700)
	makePayload(t, filepath.Join(p, "pak01_dir.vpk"), "def")
	r := conflictScan(g, true)
	if len(r.Conflicts) != 0 || r.Readable != 2 {
		t.Fatal(r)
	}
}
func TestResourceHashExternal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 3, 1, []byte("pre"), []byte("_data"), crc32.ChecksumIEEE([]byte("predata")), 4)
	es, e := readVPK(p)
	if e != nil {
		t.Fatal(e)
	}
	h, e := resourceHash(p, es[0])
	if e != nil || len(h) != 64 {
		t.Fatal(h, e)
	}
	os.Remove(filepath.Join(filepath.Dir(p), "pak01_003.vpk"))
	if _, e = resourceHash(p, es[0]); e == nil {
		t.Fatal("accepted missing shard")
	}
}
func fakeTrial(s []string) (int, error) {
	m := map[string]bool{}
	for _, v := range s {
		m[v] = true
	}
	if m["a"] && m["d"] || m["b"] {
		return 1, nil
	}
	return 2, nil
}
func TestMinimizeInteraction(t *testing.T) {
	r, ok, e := minimizeCrash([]string{"a", "c", "d", "e"}, fakeTrial)
	if e != nil || !ok || len(r) != 2 || r[0] != "a" || r[1] != "d" {
		t.Fatal(r, ok, e)
	}
}
func TestFindMultiple(t *testing.T) {
	r, ok, e := findRepair([]string{"a", "b", "c", "d", "e"}, fakeTrial, func(s []string) (string, error) { return s[0], nil })
	if e != nil || !ok || len(r) != 2 {
		t.Fatal(r, ok, e)
	}
}
func TestCancelSearch(t *testing.T) {
	r, ok, e := findRepair([]string{"a", "b"}, func([]string) (int, error) { return 0, nil }, func(s []string) (string, error) { t.Fatal("unexpected choose"); return "", nil })
	if e != nil || ok || r != nil {
		t.Fatal(r, ok, e)
	}
}
func TestFindInvalidChoice(t *testing.T) {
	_, ok, e := findRepair([]string{"b"}, fakeTrial, func([]string) (string, error) { return "a", nil })
	if ok || e == nil {
		t.Fatal(ok, e)
	}
}
