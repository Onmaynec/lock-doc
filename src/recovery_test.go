package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func recoveryFixture(t *testing.T) (string,string,Journal) {
	t.Helper()
	g,d:=setup(t)
	for _,n:=range []string{"pak01_dir.vpk","pak02_dir.vpk"} {
		if err:=os.WriteFile(filepath.Join(d,n),[]byte(n),0600); err!=nil { t.Fatal(err) }
	}
	j,err:=plan(g,d,[]string{filepath.Join(d,"pak01_dir.vpk")})
	if err!=nil { t.Fatal(err) }
	return g,d,j
}
func TestRecoveryLockExcludesSecondOperation(t *testing.T) {
	g,_,_:=recoveryFixture(t)
	if err:=withRecoveryLock(g,func()error{
		if err:=withRecoveryLock(g,func()error{t.Fatal("second operation entered");return nil});err==nil {
			t.Fatal("second lock acquired")
		}
		return nil
	});err!=nil { t.Fatal(err) }
	if err:=withRecoveryLock(g,func()error{return nil});err!=nil { t.Fatal("lock not released",err) }
}
func TestRecoveryNoClobber(t *testing.T) {
	d:=t.TempDir()
	a,b:=filepath.Join(d,"a"),filepath.Join(d,"b")
	os.WriteFile(a,[]byte("original"),0600)
	os.WriteFile(b,[]byte("other"),0600)
	if err:=moveNoReplace(a,b);err==nil { t.Fatal("overwrote destination") }
	for p,want:=range map[string]string{a:"original",b:"other"} {
		got,err:=os.ReadFile(p)
		if err!=nil || string(got)!=want { t.Fatal(p,string(got),err) }
	}
}
func TestRecoveryPartialLinkMove(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	b:=backup(g)
	if err:=os.Mkdir(b,0700);err!=nil { t.Fatal(err) }
	if err:=writeJournal(b,j);err!=nil { t.Fatal(err) }
	p:=filepath.Join(d,"pak01_dir.vpk")
	if err:=os.Link(p,filepath.Join(b,"pak01_dir.vpk"));err!=nil { t.Fatal(err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
	if !regular(p)||exists(b) { t.Fatal("interrupted stage not restored") }
}
func TestRecoveryPartialReturn(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	if err:=stage(g,j);err!=nil { t.Fatal(err) }
	b:=backup(g)
	for _,n:=range []string{filepath.Join(b,"active.done"),filepath.Join(d,"pak01_dir.vpk")} {
		if err:=os.Remove(n);err!=nil { t.Fatal(err) }
	}
	if err:=marker(b,"links.cleared");err!=nil { t.Fatal(err) }
	if err:=os.Link(filepath.Join(b,"pak01_dir.vpk"),filepath.Join(d,"pak01_dir.vpk"));err!=nil { t.Fatal(err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
	if exists(b) { t.Fatal("backup remains") }
	for _,n:=range []string{"pak01_dir.vpk","pak02_dir.vpk"} {
		data,err:=os.ReadFile(filepath.Join(d,n))
		if err!=nil||string(data)!=n { t.Fatal(n,err) }
	}
}
func TestRecoveryUnknownBackupFile(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	if err:=stage(g,j);err!=nil { t.Fatal(err) }
	p:=filepath.Join(backup(g),"keep.txt")
	if err:=os.WriteFile(p,[]byte("keep"),0600);err!=nil { t.Fatal(err) }
	if err:=restore(g);err==nil { t.Fatal("unknown file ignored") }
	if !regular(p)||!regular(filepath.Join(d,"pak01_dir.vpk"))||!regular(filepath.Join(backup(g),"active.done")) { t.Fatal("session changed") }
	if err:=os.Remove(p);err!=nil { t.Fatal(err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
}
func TestRecoveryStalePlan(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	p:=filepath.Join(d,"pak03_dir.vpk")
	if err:=os.WriteFile(p,[]byte("new"),0600);err!=nil { t.Fatal(err) }
	if err:=stage(g,j);err==nil { t.Fatal("stale plan accepted") }
	if exists(backup(g))||!regular(p) { t.Fatal("stale plan modified archives") }
}
func TestRecoveryInvalidJournalBeforeMove(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	j.Moves[0].Original="../outside"
	if err:=stage(g,j);err==nil { t.Fatal("invalid plan accepted") }
	if exists(backup(g))||!regular(filepath.Join(d,"pak01_dir.vpk")) { t.Fatal("invalid plan modified files") }
}
func TestRecoveryEmptyDirectoryRetry(t *testing.T) {
	g,_,_:=recoveryFixture(t)
	if err:=os.Mkdir(backup(g),0700);err!=nil { t.Fatal(err) }
	if err:=restore(g);err!=nil||exists(backup(g)) { t.Fatal(err) }
}
func TestRecoveryJournalExclusive(t *testing.T) {
	g,_,j:=recoveryFixture(t)
	b:=backup(g)
	if err:=os.Mkdir(b,0700);err!=nil { t.Fatal(err) }
	if err:=writeJournal(b,j);err!=nil { t.Fatal(err) }
	if err:=writeJournal(b,j);err==nil { t.Fatal("journal replaced") }
	if _,err:=loadJournal(g);err!=nil { t.Fatal(err) }
}
func TestRecoveryErrorReleasesLock(t *testing.T) {
	g,_,_:=recoveryFixture(t)
	err:=withRecoveryLock(g,func()error{return errors.New("injected failure")})
	if err==nil||!strings.Contains(err.Error(),"injected failure") { t.Fatal(err) }
	if err:=withRecoveryLock(g,func()error{return nil});err!=nil { t.Fatal(err) }
}
