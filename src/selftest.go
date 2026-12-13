package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"time"
)

type SelfTestResult struct {
	Version string `json:"version"`
	Passed []string `json:"passed"`
	Error string `json:"error,omitempty"`
	ElapsedMS int64 `json:"elapsed_ms"`
}

// Only synthetic files in a freshly allocated temporary directory. Never
// discovers Steam or accepts a real installation path.
func selfTestVPK(p string, data []byte) error {
	var tree, out bytes.Buffer
	tree.WriteString("vxml_c\x00panorama/layout\x00selftest\x00")
	for _, v := range []any{crc32.ChecksumIEEE(data), uint16(0), uint16(0x7fff), uint32(0), uint32(len(data)), uint16(0xffff)} {
		if err:=binary.Write(&tree,binary.LittleEndian,v);err!=nil { return err }
	}
	tree.Write([]byte{0,0,0})
	if err:=binary.Write(&out,binary.LittleEndian,[]uint32{0x55aa1234,2,uint32(tree.Len()),uint32(len(data)),0,0,0});err!=nil { return err }
	out.Write(tree.Bytes())
	out.Write(data)
	return writeExclusiveSynced(p,out.Bytes())
}

func runSelfTest() (r SelfTestResult, err error) {
	r.Version=version
	start:=time.Now()
	defer func(){
		r.ElapsedMS=time.Since(start).Milliseconds()
		if err!=nil { r.Error=err.Error() }
	}()
	root,err:=os.MkdirTemp("","lockdoctor-selftest-")
	if err!=nil { return r,err }
	defer func(){
		if e:=os.RemoveAll(root); e!=nil && err==nil { err=fmt.Errorf("очистка временной папки: %w",e) }
	}()
	g,err:=filepath.EvalSymlinks(root)
	if err!=nil { return r,err }
	d:=filepath.Join(citadel(g),"addons")
	if err=os.MkdirAll(d,0700);err!=nil { return r,err }
	a,b:=filepath.Join(d,"pak01_dir.vpk"),filepath.Join(d,"pak02_dir.vpk")
	if err=selfTestVPK(a,[]byte("synthetic A"));err!=nil { return r,err }
	if err=selfTestVPK(b,[]byte("synthetic B"));err!=nil { return r,err }
	h1,_,err:=fileDigest(a);if err!=nil { return r,err }
	h2,_,err:=fileDigest(b);if err!=nil { return r,err }
	s:=scan(g,"selftest")
	if s.Scanned!=2 || len(s.Hits)!=2 || len(s.Collisions)!=1 || len(s.Errors)!=0 { return r,fmt.Errorf("сканирование: неожиданный результат") }
	r.Passed=append(r.Passed,"scan")
	for _,p:=range []string{a,b} {
		audit:=auditArchive(p,true)
		if audit.Checked!=1||audit.Issues!=0 { return r,fmt.Errorf("CRC32: неожиданный результат") }
	}
	r.Passed=append(r.Passed,"crc32")
	c:=conflictScan(g,true)
	if len(c.Conflicts)!=1||c.Conflicts[0].Kind!="different"||len(c.Errors)!=0 { return r,fmt.Errorf("SHA-256 ресурсов: неожиданный результат") }
	r.Passed=append(r.Passed,"conflicts")
	j,err:=plan(g,d,[]string{a});if err!=nil { return r,err }
	if err=stage(g,j);err!=nil { return r,err }
	status,err:=inspectRecovery(g)
	if err!=nil { return r,err }
	if status.Phase!="active"||status.Integrity!="sha256-matched"||!same(a,filepath.Join(backup(g),"pak02_dir.vpk"))||exists(b) { return r,fmt.Errorf("изоляция: неожиданный результат") }
	r.Passed=append(r.Passed,"isolation")
	if err=restore(g);err!=nil { return r,err }
	x,_,err:=fileDigest(a);if err!=nil { return r,err }
	y,_,err:=fileDigest(b);if err!=nil { return r,err }
	if x!=h1||y!=h2||exists(backup(g)) { return r,fmt.Errorf("откат: контрольные суммы или состояние не совпали") }
	r.Passed=append(r.Passed,"verified-rollback")
	return r,nil
}
func selfTestUI(out string) error {
	heading("САМОПРОВЕРКА / СИНТЕТИЧЕСКИЕ VPK")
	fmt.Println("  Steam и реальные файлы игры не используются.")
	r,err:=runSelfTest()
	for _,p:=range r.Passed { ok(p) }
	if out!="" {
		if e:=saveJSON(out,r);e!=nil { return e }
	}
	if err!=nil { return err }
	ok("SELFTEST PASS")
	return nil
}
