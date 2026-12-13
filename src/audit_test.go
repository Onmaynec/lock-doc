package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func payloadFixture(t *testing.T, p string, v uint32, arch uint16, offset uint32, pre, data []byte, crc uint32, declaredLen uint32) {
	t.Helper()
	var tree, b bytes.Buffer
	tree.WriteString("vtex_c\x00materials/test\x00texture\x00")
	for _, x := range []any{crc, uint16(len(pre)), arch, offset, declaredLen, uint16(0xffff)} {
		if e := binary.Write(&tree, binary.LittleEndian, x); e != nil {
			t.Fatal(e)
		}
	}
	tree.Write(pre)
	tree.Write([]byte{0, 0, 0})
	binary.Write(&b, binary.LittleEndian, []uint32{0x55aa1234, v, uint32(tree.Len())})
	if v == 2 {
		n := uint32(0)
		if arch == 0x7fff {
			n = uint32(len(data))
		}
		binary.Write(&b, binary.LittleEndian, []uint32{n, 0, 0, 0})
	}
	b.Write(tree.Bytes())
	if arch == 0x7fff {
		b.Write(data)
	}
	if e := os.WriteFile(p, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if arch != 0x7fff {
		if e := os.WriteFile(p[:len(p)-8]+"_003.vpk", data, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestAuditEmbeddedCRC(t *testing.T) {
	for _, v := range []uint32{1, 2} {
		p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
		payloadFixture(t, p, v, 0x7fff, 1, []byte("pre"), []byte("_data"), crc32.ChecksumIEEE([]byte("predata")), 4)
		a := auditArchive(p, true)
		if a.Checked != 1 || a.Issues != 0 {
			t.Fatalf("%+v", a)
		}
	}
}
func TestAuditExternalCRC(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 3, 1, []byte("pre"), []byte("_data"), crc32.ChecksumIEEE([]byte("predata")), 4)
	a := auditArchive(p, true)
	if a.Checked != 1 || a.Issues != 0 {
		t.Fatalf("%+v", a)
	}
}
func TestAuditCRCFailure(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 0x7fff, 0, nil, []byte("bad"), crc32.ChecksumIEEE([]byte("ok!")), 3)
	a := auditArchive(p, true)
	if a.Issues != 1 || a.Checked != 0 || !strings.Contains(a.Examples[0], "CRC32") {
		t.Fatalf("%+v", a)
	}
	if a := auditArchive(p, false); a.Issues != 0 {
		t.Fatal(a)
	}
}
func TestAuditBounds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 0x7fff, 2, nil, []byte("abc"), 0, 3)
	a := auditArchive(p, false)
	if a.Issues != 1 || a.Checked != 0 {
		t.Fatal(a)
	}
}
func TestAuditMissingExternal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 3, 0, nil, []byte("abc"), 0, 3)
	os.Remove(filepath.Join(filepath.Dir(p), "pak01_003.vpk"))
	a := auditArchive(p, true)
	if a.Issues != 1 || a.Checked != 0 {
		t.Fatal(a)
	}
}
func TestAuditPreloadOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pak01_dir.vpk")
	payloadFixture(t, p, 2, 0x7fff, 0, []byte("abc"), nil, crc32.ChecksumIEEE([]byte("abc")), 0)
	a := auditArchive(p, true)
	if a.Issues != 0 || a.Checked != 1 {
		t.Fatal(a)
	}
}
func TestImportReport(t *testing.T) {
	s := "\ufeffLocal Addon Analysis\n\npak01_dir.vpk\n\nMod A\n\nby Author • 100% match\n\nAuto-Added to Library\npak01_dir.vpk\nMod B\nby Other\n610279_pak35_dir.vpk\nDownloaded Mod (ID: 610279)\nCurrently disabled - ready to enable\nErrors (1)\npak02_dir.vpk\nNot a mod\n"
	m, e := parseModReport(strings.NewReader(s))
	if e != nil || len(m) != 1 || len(m["pak01_dir.vpk"]) != 2 || m["pak01_dir.vpk"][0].Name != "Mod A" {
		t.Fatalf("%+v %v", m, e)
	}
}
func TestJSONNoOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.json")
	if e := saveJSON(p, map[string]string{"status": "original"}); e != nil {
		t.Fatal(e)
	}
	if e := saveJSON(p, map[string]string{"status": "new"}); e == nil {
		t.Fatal("overwrote")
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "original") {
		t.Fatal(string(b))
	}
}
func TestAddonSpace(t *testing.T) {
	if !addonName.MatchString("addons 2") || addonName.MatchString("addons_backup") {
		t.Fatal("wrong scope")
	}
}
