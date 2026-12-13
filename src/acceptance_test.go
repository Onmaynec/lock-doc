package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAcceptanceSynthetic(t *testing.T) {
	r:=runAcceptance("")
	if r.failed()||r.Scope!="synthetic"||len(r.Checks)!=6 { t.Fatalf("%+v",r) }
	for _,c:=range r.Checks[:5] { if c.Status!="pass" { t.Fatal(c) } }
	if r.Checks[5].Status!="skipped" { t.Fatal(r.Checks[5]) }
}
func TestAcceptanceInventory(t *testing.T) {
	g,d:=setup(t)
	p:=filepath.Join(d,"pak01_dir.vpk")
	if err:=selfTestVPK(p,[]byte("data"));err!=nil { t.Fatal(err) }
	part:=filepath.Join(d,"pak01_000.vpk")
	if err:=os.WriteFile(part,[]byte("shard"),0600);err!=nil { t.Fatal(err) }
	a,err:=acceptanceInventory(g)
	if err!=nil||len(a)!=2 { t.Fatal(a,err) }
	if err:=os.WriteFile(part,[]byte("other"),0600);err!=nil { t.Fatal(err) }
	b,err:=acceptanceInventory(g)
	if err!=nil||a["addons/pak01_000.vpk"]==b["addons/pak01_000.vpk"] { t.Fatal(a,b,err) }
}
func TestAcceptanceRealReadOnly(t *testing.T) {
	g,d:=setup(t)
	if err:=selfTestVPK(filepath.Join(d,"pak01_dir.vpk"),[]byte("data"));err!=nil { t.Fatal(err) }
	var r AcceptanceReport
	acceptanceReal(g,&r)
	if r.failed()||len(r.Checks)!=2||r.Checks[1].Status!="pass" { t.Fatalf("%+v",r) }
	if exists(backup(g))||exists(filepath.Join(citadel(g),"lockdoctor-operation.lock")) { t.Fatal("real scan created recovery files") }
}
func TestAcceptanceActiveSession(t *testing.T) {
	g,_:=setup(t)
	if err:=os.Mkdir(backup(g),0700);err!=nil { t.Fatal(err) }
	var r AcceptanceReport
	acceptanceReal(g,&r)
	if !r.failed()||len(r.Checks)!=1 { t.Fatal(r) }
}
func TestAcceptanceRejectsReportInGame(t *testing.T) {
	g,_:=setup(t)
	for _,name:=range []string{"game/citadel/gameinfo.gi","game/bin/win64/deadlock.exe"} {
		p:=filepath.Join(g,filepath.FromSlash(name))
		if err:=os.MkdirAll(filepath.Dir(p),0700);err!=nil { t.Fatal(err) }
		if err:=os.WriteFile(p,[]byte("fixture"),0600);err!=nil { t.Fatal(err) }
	}
	out:=filepath.Join(g,"acceptance.json")
	if err:=acceptanceUI(g,out);err==nil||exists(out) { t.Fatal("report in game accepted",err) }
}
