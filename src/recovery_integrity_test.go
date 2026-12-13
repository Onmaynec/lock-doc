package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryFingerprintJournal(t *testing.T) {
	g,d,j := recoveryFixture(t)
	if err:=stage(g,j); err!=nil { t.Fatal(err) }
	got,err:=loadJournal(g)
	if err!=nil||got.Schema!=recoverySchema||len(got.Fingerprints)!=2 { t.Fatalf("%+v %v",got,err) }
	h,n,err:=fileDigest(filepath.Join(backup(g),"pak02_dir.vpk"))
	if err!=nil||got.Fingerprints["pak02_dir.vpk"]!=(RecoveryFingerprint{h,n}) { t.Fatal(got,err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
	if !regular(filepath.Join(d,"pak02_dir.vpk")) { t.Fatal("missing original") }
}
func TestRecoveryFingerprintRejectsInPlaceChange(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	if err:=stage(g,j);err!=nil { t.Fatal(err) }
	p:=filepath.Join(d,"pak01_dir.vpk")
	original:=filepath.Join(backup(g),"pak02_dir.vpk")
	if !same(p,original) { t.Fatal("missing link") }
	// Same file identity, same length, changed bytes.
	if err:=os.WriteFile(p,[]byte("pakXX_dir.vpk"),0600);err!=nil { t.Fatal(err) }
	r,err:=inspectRecovery(g)
	if err==nil||r.Integrity=="sha256-matched" { t.Fatal(r,err) }
	if err:=restore(g);err==nil||!strings.Contains(err.Error(),"SHA-256") { t.Fatal(err) }
	if !same(p,original)||!regular(filepath.Join(backup(g),"active.done")) { t.Fatal("failed preflight changed session") }
	data,err:=os.ReadFile(original)
	if err!=nil||string(data)!="pakXX_dir.vpk" { t.Fatal(string(data),err) }
}
func TestRecoveryFingerprintInterruptedStage(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	if err:=fingerprintJournal(d,&j);err!=nil { t.Fatal(err) }
	b:=backup(g)
	if err:=os.Mkdir(b,0700);err!=nil { t.Fatal(err) }
	if err:=writeJournal(b,j);err!=nil { t.Fatal(err) }
	if err:=os.Link(filepath.Join(d,"pak01_dir.vpk"),filepath.Join(b,"pak01_dir.vpk"));err!=nil { t.Fatal(err) }
	r,err:=inspectRecovery(g)
	if err!=nil||r.Phase!="interrupted"||r.Integrity!="sha256-matched" { t.Fatal(r,err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
}
func TestRecoveryFingerprintInvalid(t *testing.T) {
	_,d,j:=recoveryFixture(t)
	if err:=fingerprintJournal(d,&j);err!=nil { t.Fatal(err) }
	delete(j.Fingerprints,j.Moves[0].Original)
	if err:=validateRecoveryFingerprints(j);err==nil { t.Fatal("accepted incomplete schema") }
	j.Schema=0
	if err:=validateRecoveryFingerprints(j);err==nil { t.Fatal("accepted downgrade with hashes") }
	j.Schema=99
	if err:=validateRecoveryFingerprints(j);err==nil { t.Fatal("accepted unknown schema") }
}
func TestRecoveryStatusLegacy(t *testing.T) {
	g,_,j:=recoveryFixture(t)
	b:=backup(g)
	if err:=os.Mkdir(b,0700);err!=nil { t.Fatal(err) }
	if err:=writeJournal(b,j);err!=nil { t.Fatal(err) }
	r,err:=inspectRecovery(g)
	if err!=nil||r.Integrity!="legacy-unverified"||r.Files!=2 { t.Fatal(r,err) }
	if err:=restore(g);err!=nil { t.Fatal(err) }
}
func TestRecoveryStatusNoSession(t *testing.T) {
	g,_,_:=recoveryFixture(t)
	r,err:=inspectRecovery(g)
	if err!=nil||r.Phase!="none"||exists(backup(g)) { t.Fatal(r,err) }
}
func TestRecoveryStatusPreservesActive(t *testing.T) {
	g,d,j:=recoveryFixture(t)
	if err:=stage(g,j);err!=nil { t.Fatal(err) }
	r,err:=inspectRecovery(g)
	if err!=nil||r.Phase!="active"||r.Integrity!="sha256-matched" { t.Fatal(r,err) }
	if !regular(filepath.Join(backup(g),"active.done"))||!same(filepath.Join(d,"pak01_dir.vpk"),filepath.Join(backup(g),"pak02_dir.vpk")) { t.Fatal("status changed active session") }
	if err:=restore(g);err!=nil { t.Fatal(err) }
}
