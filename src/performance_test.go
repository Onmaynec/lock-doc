package main

import (
	"bytes"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPerformanceCopyExact(t *testing.T) {
	var b bytes.Buffer
	buf:=make([]byte,2)
	if err:=copyResource(&b,bytes.NewReader([]byte("abcdef")),1,4,buf);err!=nil || b.String()!="bcde" { t.Fatal(b.String(),err) }
	if err:=copyResource(io.Discard,bytes.NewReader([]byte("a")),0,2,buf);!errors.Is(err,io.ErrUnexpectedEOF) { t.Fatal(err) }
	if err:=copyResource(io.Discard,bytes.NewReader(nil),0,0,buf);err!=nil { t.Fatal(err) }
}
func TestPerformancePreloadAndPayload(t *testing.T) {
	for _,arch:=range []uint16{0x7fff,3} {
		p:=filepath.Join(t.TempDir(),"pak01_dir.vpk")
		payloadFixture(t,p,2,arch,1,[]byte("pre"),[]byte("_data"),crc32.ChecksumIEEE([]byte("predata")),4)
		entries,err:=readVPK(p)
		if err!=nil||len(entries)!=1 { t.Fatal(entries,err) }
		e:=entries[0]
		want,err:=resourceHash(p,e)
		if err!=nil { t.Fatal(err) }
		e.Preload=nil
		got,err:=resourceHashBuffered(p,e,make([]byte,2))
		if err!=nil||got!=want { t.Fatal(got,want,err) }
	}
}
func TestPerformancePreloadOnlyConflict(t *testing.T) {
	g,d:=setup(t)
	for _,n:=range []string{"pak01_dir.vpk","pak02_dir.vpk"} {
		payloadFixture(t,filepath.Join(d,n),2,0x7fff,0,[]byte("pre"),nil,crc32.ChecksumIEEE([]byte("pre")),0)
	}
	r:=conflictScan(g,true)
	if len(r.Conflicts)!=1||r.Conflicts[0].Kind!="identical" { t.Fatal(r) }
}
func TestPerformancePreloadTruncation(t *testing.T) {
	p:=filepath.Join(t.TempDir(),"pak01_dir.vpk")
	payloadFixture(t,p,2,0x7fff,0,[]byte("pre"),nil,crc32.ChecksumIEEE([]byte("pre")),0)
	es,err:=readVPK(p)
	if err!=nil||len(es)!=1 { t.Fatal(es,err) }
	e:=es[0]
	e.Preload=nil
	if err:=os.Truncate(p,e.PreloadOffset+1);err!=nil { t.Fatal(err) }
	if _,err:=resourceHash(p,e);err==nil { t.Fatal("accepted truncated preload") }
}
func TestPerformancePreloadChanged(t *testing.T) {
	p:=filepath.Join(t.TempDir(),"pak01_dir.vpk")
	payloadFixture(t,p,2,0x7fff,0,[]byte("pre"),nil,crc32.ChecksumIEEE([]byte("pre")),0)
	es,err:=readVPK(p)
	if err!=nil||len(es)!=1 { t.Fatal(es,err) }
	e:=es[0]
	e.Preload=nil
	f,err:=os.OpenFile(p,os.O_WRONLY,0600)
	if err!=nil { t.Fatal(err) }
	_,err=f.WriteAt([]byte("xxx"),e.PreloadOffset)
	f.Close()
	if err!=nil { t.Fatal(err) }
	if _,err:=resourceHash(p,e);err==nil { t.Fatal("accepted changed preload") }
}
func TestPerformanceCollisionOwners(t *testing.T) {
	g,d:=setup(t)
	var paths []string
	for _,n:=range []string{"pak01_dir.vpk","pak02_dir.vpk","pak03_dir.vpk"} {
		p:=filepath.Join(d,n)
		fixture(t,p,2,"common",0x7fff)
		paths=append(paths,p)
	}
	fixture(t,filepath.Join(d,"pak04_dir.vpk"),2,"unique",0x7fff)
	p:=filepath.Join(d,"profile")
	if err:=os.Mkdir(p,0700);err!=nil { t.Fatal(err) }
	fixture(t,filepath.Join(p,"pak01_dir.vpk"),2,"common",0x7fff)
	r:=scan(g,"all")
	if r.Scanned!=5||len(r.Collisions)!=1||!reflect.DeepEqual(r.Collisions[0].Files,paths) { t.Fatal(r) }
}
func BenchmarkResourceCopyReuse(b *testing.B) {
	data:=bytes.Repeat([]byte{7},1<<20)
	r:=bytes.NewReader(data)
	buf:=make([]byte,diagnosticBufferSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i:=0;i<b.N;i++ {
		if err:=copyResource(io.Discard,r,0,int64(len(data)),buf);err!=nil { b.Fatal(err) }
	}
}
