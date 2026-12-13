package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
)

type AcceptanceCheck struct {
	ID string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}
type AcceptanceReport struct {
	Version string `json:"version"`
	OS string `json:"os"`
	Arch string `json:"arch"`
	Created string `json:"created"`
	ElapsedMS int64 `json:"elapsed_ms"`
	Scope string `json:"scope"`
	Checks []AcceptanceCheck `json:"checks"`
	ManualPending []string `json:"manual_pending"`
}
func (r *AcceptanceReport) add(id,status,detail string) {
	r.Checks=append(r.Checks,AcceptanceCheck{id,status,detail})
}
func (r AcceptanceReport) failed() bool {
	for _,c:=range r.Checks { if c.Status=="fail" { return true } }
	return false
}

// A separate temporary game per scenario; never accepts a user directory.
func acceptanceFixture(fn func(g,d string,j Journal) error) (err error) {
	root,err:=os.MkdirTemp("","lockdoctor-acceptance-")
	if err!=nil { return err }
	defer func(){
		if e:=os.RemoveAll(root);e!=nil && err==nil { err=e }
	}()
	g,err:=filepath.EvalSymlinks(root)
	if err!=nil { return err }
	d:=filepath.Join(citadel(g),"addons")
	if err=os.MkdirAll(d,0700);err!=nil { return err }
	a,b:=filepath.Join(d,"pak01_dir.vpk"),filepath.Join(d,"pak02_dir.vpk")
	if err=selfTestVPK(a,[]byte("synthetic A"));err!=nil { return err }
	if err=selfTestVPK(b,[]byte("synthetic B"));err!=nil { return err }
	j,err:=plan(g,d,[]string{a})
	if err!=nil { return err }
	return fn(g,d,j)
}

func acceptanceInterrupted() error {
	return acceptanceFixture(func(g,d string,j Journal) error {
		before,err:=acceptanceInventory(g)
		if err!=nil { return err }
		if err=fingerprintJournal(d,&j);err!=nil { return err }
		b:=backup(g)
		if err=os.Mkdir(b,0700);err!=nil { return err }
		if err=writeJournal(b,j);err!=nil { return err }
		name:="pak01_dir.vpk"
		if err=os.Link(filepath.Join(d,name),filepath.Join(b,name));err!=nil { return err }
		if err=restore(g);err!=nil { return err }
		after,err:=acceptanceInventory(g)
		if err!=nil { return err }
		if exists(b)||!reflect.DeepEqual(before,after) { return fmt.Errorf("прерванный перенос: исходное состояние не восстановлено") }
		return nil
	})
}
func acceptanceConflict() error {
	return acceptanceFixture(func(g,d string,j Journal) error {
		if err:=stage(g,j);err!=nil { return err }
		p:=filepath.Join(d,"pak01_dir.vpk")
		original:=filepath.Join(backup(g),"pak02_dir.vpk")
		if err:=os.Remove(p);err!=nil { return err }
		if err:=writeExclusiveSynced(p,[]byte("synthetic external replacement"));err!=nil { return err }
		h,_,err:=fileDigest(original)
		if err!=nil { return err }
		if err=restore(g);err==nil { return fmt.Errorf("конфликт назначения не остановил откат") }
		data,err:=os.ReadFile(p)
		if err!=nil||string(data)!="synthetic external replacement" { return fmt.Errorf("посторонний файл не сохранён") }
		got,_,err:=fileDigest(original)
		if err!=nil||got!=h||!regular(filepath.Join(backup(g),"active.done")) { return fmt.Errorf("оригинал или маркер изменился") }
		return nil
	})
}
func acceptanceContentChange() error {
	return acceptanceFixture(func(g,d string,j Journal) error {
		if err:=stage(g,j);err!=nil { return err }
		p:=filepath.Join(d,"pak01_dir.vpk")
		original:=filepath.Join(backup(g),"pak02_dir.vpk")
		data,err:=os.ReadFile(p)
		if err!=nil||len(data)==0 { return fmt.Errorf("не удалось прочитать синтетический VPK") }
		data[len(data)-1]^=1
		if err=os.WriteFile(p,data,0600);err!=nil { return err }
		if err=restore(g);err==nil||!strings.Contains(err.Error(),"SHA-256") { return fmt.Errorf("изменение содержимого не обнаружено") }
		if !same(p,original)||!regular(filepath.Join(backup(g),"active.done")) { return fmt.Errorf("сессия изменена при отказе") }
		return nil
	})
}
func acceptanceLock() error {
	return acceptanceFixture(func(g,d string,j Journal) error {
		if err:=withRecoveryLock(g,func() error {
			entered:=false
			err:=withRecoveryLock(g,func() error { entered=true;return nil })
			if entered||err==nil { return fmt.Errorf("второй экземпляр получил блокировку") }
			return nil
		});err!=nil { return err }
		return withRecoveryLock(g,func() error { return nil })
	})
}

// Only named addon trees. Reject symlinks/junctions instead of silently
// reporting a complete inventory after skipping them. No files are created.
func acceptanceInventory(g string) (map[string]RecoveryFingerprint,error) {
	c:=citadel(g)
	real,err:=filepath.EvalSymlinks(c)
	if err!=nil||!strings.EqualFold(real,c) { return nil,fmt.Errorf("каталог citadel недоступен или является ссылкой") }
	dirs,err:=os.ReadDir(c)
	if err!=nil { return nil,err }
	result:=map[string]RecoveryFingerprint{}
	for _,d:=range dirs {
		if !addonName.MatchString(d.Name()) { continue }
		root:=filepath.Join(c,d.Name())
		if !d.IsDir() { return nil,fmt.Errorf("нестандартный каталог addons: %s",d.Name()) }
		err=filepath.WalkDir(root,func(p string,e os.DirEntry,err error) error {
			if err!=nil { return err }
			if e.Type()&os.ModeSymlink!=0 { return fmt.Errorf("ссылка в дереве addons: %s",relpath(g,p)) }
			if e.IsDir() {
				real,err:=filepath.EvalSymlinks(p)
				if err!=nil||!strings.EqualFold(real,p) { return fmt.Errorf("каталог недоступен или является ссылкой: %s",relpath(g,p)) }
				return nil
			}
			if !strings.EqualFold(filepath.Ext(p),".vpk") { return nil }
			hash,size,err:=fileDigest(p)
			if err!=nil { return err }
			result[filepath.ToSlash(relpath(g,p))]=RecoveryFingerprint{hash,size}
			return nil
		})
		if err!=nil { return nil,err }
	}
	return result,nil
}

// Real game pass is read-only and optional. It proves equality of the
// observed inventories, not a guarantee against external concurrent writes.
func acceptanceReal(g string,r *AcceptanceReport) {
	if exists(backup(g)) { r.add("AT-04","fail","Есть активная сессия; сначала штатный откат.");return }
	if err:=closed();err!=nil { r.add("AT-04","fail",err.Error());return }
	build:=gameBuild(g)
	fmt.Println("  SHA-256 исходных модов...")
	before,err:=acceptanceInventory(g)
	if err!=nil { r.add("AT-04","fail",err.Error());return }
	if len(before)==0 { r.add("AT-04","skipped","Нет VPK для проверки сохранности.");return }
	fmt.Println("  Диагностика индексов, границ и пересечений...")
	s:=scan(g,"all")
	a:=auditGame(g,false)
	c:=conflictScan(g,false)
	issues:=0
	for _,v:=range a.Archives { issues+=v.Issues }
	r.add("real-diagnostics","observed",fmt.Sprintf("VPK: %d; прочитано: %d/%d; ошибки сканирования: %d; ошибки обхода аудита: %d; замечания аудита: %d; пересечения: %d; ошибки сравнения: %d",len(before),s.Scanned,s.Total,len(s.Errors),len(a.ScanErrors),issues,len(c.Conflicts),len(c.Errors)))
	fmt.Println("  Повторная проверка SHA-256 модов...")
	after,err:=acceptanceInventory(g)
	if err!=nil { r.add("AT-04","fail",err.Error());return }
	if err=closed();err!=nil { r.add("AT-04","fail",err.Error());return }
	if exists(backup(g))||gameBuild(g)!=build||!reflect.DeepEqual(before,after) {
		r.add("AT-04","fail","Состояние изменилось во время проверки; причину изменения необходимо установить.")
		return
	}
	r.add("AT-04","pass",fmt.Sprintf("Имена, размеры и SHA-256 %d VPK совпали до и после диагностики.",len(before)))
}

func runAcceptance(g string) AcceptanceReport {
	start:=time.Now()
	r:=AcceptanceReport{Version:version,OS:runtime.GOOS,Arch:runtime.GOARCH,Created:start.UTC().Format(time.RFC3339),Scope:"synthetic",ManualPending:[]string{"AT-01","AT-02","AT-03","AT-05","AT-06","AT-07","AT-08","AT-09","AT-10","AT-11","AT-12","AT-13","AT-14","AT-15","AT-16","AT-17"}}
	checks:=[]struct{id string; run func()error}{
		{"selftest",func()error{_,err:=runSelfTest();return err}},
		{"interrupted-transfer",acceptanceInterrupted},
		{"destination-conflict",acceptanceConflict},
		{"content-change",acceptanceContentChange},
		{"operation-lock",acceptanceLock},
	}
	for _,c:=range checks {
		if err:=c.run();err!=nil { r.add(c.id,"fail",err.Error()) } else { r.add(c.id,"pass","Синтетический сценарий пройден.") }
	}
	if g!="" {
		r.Scope="synthetic+real-readonly"
		if r.failed() { r.add("AT-04","skipped","Сначала устраните ошибки синтетических испытаний.") } else { acceptanceReal(g,&r) }
	} else { r.add("AT-04","skipped","Путь реальной игры не указан; файлы игры не читались.") }
	r.ElapsedMS=time.Since(start).Milliseconds()
	return r
}

func acceptanceUI(game,out string) error {
	g:=""
	if game!="" {
		var err error
		g,err=selectGame(game)
		if err!=nil { return err }
		if out!="" {
			p,err:=filepath.Abs(out)
			if err!=nil { return err }
			dir,err:=filepath.EvalSymlinks(filepath.Dir(p))
			if err!=nil { return err }
			if inside(g,filepath.Join(dir,filepath.Base(p))) { return fmt.Errorf("сохраните отчёт вне папки игры") }
		}
	}
	heading("ПРИЁМОЧНАЯ ДИАГНОСТИКА")
	fmt.Println("  Синтетические проверки; реальные файлы не изменяются.")
	r:=runAcceptance(g)
	for _,c:=range r.Checks {
		fmt.Printf("  [%s] %s: %s\n",c.Status,c.ID,safeEvidence(c.Detail))
	}
	fmt.Printf("  Время: %s. Ручная приёмка остаётся обязательной.\n",time.Duration(r.ElapsedMS)*time.Millisecond)
	if out!="" {
		if err:=saveJSON(out,r);err!=nil { return err }
		ok("Отчёт сохранён. Проверьте личные пути перед отправкой.")
	}
	if r.failed() { return fmt.Errorf("приёмочная диагностика выявила ошибки") }
	return nil
}
