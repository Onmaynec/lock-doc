package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const recoveryJournalLimit = 8 << 20

// Lock only cooperating LockDoctor processes. Never unlink the lock file:
// another process could otherwise lock a different inode at the same path.
func withRecoveryLock(g string, fn func() error) error {
	c := citadel(g)
	resolved, err := filepath.EvalSymlinks(c)
	if err != nil || !strings.EqualFold(resolved, c) {
		return errors.New("каталог citadel недоступен или является ссылкой")
	}
	p := filepath.Join(c, "lockdoctor-operation.lock")
	if exists(p) && !regular(p) {
		return errors.New("необычный файл блокировки; операция запрещена")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	pathInfo, err := os.Lstat(p)
	if err != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(info, pathInfo) {
		return errors.New("файл блокировки изменился")
	}
	if err = lockRecoveryFile(f); err != nil {
		return err
	}
	return fn()
}

func recoveryFolder(g string) (string, error) {
	b := backup(g)
	info, err := os.Lstat(b)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(b)
	if err != nil || !info.IsDir() || !strings.EqualFold(real, b) {
		return "", errors.New("резервная папка недоступна или является ссылкой")
	}
	return b, nil
}

func validateJournal(g string, j Journal) error {
	c := citadel(g)
	if !filepath.IsLocal(j.Folder) || j.Folder == "." || filepath.Clean(j.Folder) != j.Folder {
		return errors.New("некорректная папка восстановления")
	}
	parts := strings.Split(j.Folder, string(os.PathSeparator))
	p := filepath.Join(c, j.Folder)
	if !addonName.MatchString(parts[0]) || !inside(c, p) || p == c {
		return errors.New("некорректная папка восстановления")
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil || !strings.EqualFold(real, p) {
		return errors.New("папка восстановления изменена или является ссылкой")
	}
	info, err := os.Lstat(p)
	if err != nil || !info.IsDir() {
		return errors.New("папка восстановления недоступна")
	}
	if len(j.Moves) == 0 {
		return errors.New("пустой план восстановления")
	}
	seen, links := map[string]bool{}, map[string]bool{}
	for _, m := range j.Moves {
		o := strings.ToLower(m.Original)
		l := strings.ToLower(m.Link)
		if !numFile.MatchString(m.Original) || seen[o] || m.Link != "" && (!numFile.MatchString(m.Link) || links[l]) {
			return errors.New("некорректные имена файлов восстановления")
		}
		seen[o] = true
		if m.Link != "" {
			links[l] = true
		}
	}
	return validateRecoveryFingerprints(j)
}

// Exclusive creation, sync file contents, then publish the journal before
// touching archives. Not a guarantee against filesystem/hardware power loss.
func writeExclusiveSynced(p string, data []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func writeJournal(b string, j Journal) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > recoveryJournalLimit {
		return errors.New("журнал слишком большой")
	}
	tmp, dst := filepath.Join(b, "journal.tmp"), filepath.Join(b, "journal.json")
	if exists(dst) {
		return errors.New("журнал уже существует")
	}
	if err = writeExclusiveSynced(tmp, data); err != nil {
		return err
	}
	return moveNoReplace(tmp, dst)
}
func marker(b, name string) error {
	return writeExclusiveSynced(filepath.Join(b, name), []byte("1"))
}

func loadJournal(g string) (Journal, error) {
	var j Journal
	b, err := recoveryFolder(g)
	if err != nil {
		return j, err
	}
	p := filepath.Join(b, "journal.json")
	if !regular(p) {
		return j, errors.New("нет обычного журнала восстановления; не удаляйте резервную папку")
	}
	f, err := os.Open(p)
	if err != nil {
		return j, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, recoveryJournalLimit+1))
	if err != nil {
		return j, err
	}
	if len(data) > recoveryJournalLimit {
		return j, errors.New("журнал слишком большой")
	}
	if err = json.Unmarshal(data, &j); err != nil {
		return j, err
	}
	if err = validateJournal(g, j); err != nil {
		return j, err
	}
	return j, validateBackupContents(b,j)
}

func validateBackupContents(b string, j Journal) error {
	allowed := map[string]bool{"journal.json":true, "stage.done":true, "active.done":true, "links.cleared":true}
	for _, m := range j.Moves {
		allowed[m.Original] = true
	}
	entries, err := os.ReadDir(b)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "journal.tmp" && regular(filepath.Join(b,name)) && same(filepath.Join(b,name),filepath.Join(b,"journal.json")) {
			continue // crash between linking the synced journal and unlinking tmp
		}
		if !allowed[name] || !regular(filepath.Join(b,name)) {
			return fmt.Errorf("неожиданный файл в резервной папке: %s; ничего не удаляйте", name)
		}
	}
	if exists(filepath.Join(b,"active.done")) && (!exists(filepath.Join(b,"stage.done")) || exists(filepath.Join(b,"links.cleared"))) {
		return errors.New("противоречивые маркеры сессии; требуется ручная проверка")
	}
	return nil
}

// Linking is an atomic no-clobber creation on supported filesystems. If the
// process stops before unlinking, both names point to the same original and
// a subsequent restore can finish without overwriting anything.
func moveNoReplace(src, dst string) error {
	if !regular(src) {
		return fmt.Errorf("источник недоступен: %s",src)
	}
	if exists(dst) {
		if !regular(dst) || !same(src,dst) {
			return fmt.Errorf("файл назначения уже существует: %s",dst)
		}
	} else if err := os.Link(src,dst); err != nil {
		return fmt.Errorf("не удалось создать имя без перезаписи: %w",err)
	}
	if !regular(dst) || !same(src,dst) {
		return errors.New("файл назначения изменился")
	}
	return os.Remove(src)
}

func stage(g string, j Journal) error {
	return withRecoveryLock(g,func() error {
		_, err := stageUnlocked(g,j)
		return err
	})
}

// Boolean means this invocation has successfully recorded its journal and
// may attempt rollback; never restore somebody else's pre-existing session.
func stageUnlocked(g string, j Journal) (bool,error) {
	if err := validateJournal(g,j); err != nil {
		return false,err
	}
	folder := filepath.Join(citadel(g),j.Folder)
	current, _, err := numbered(folder)
	if current == nil {
		if err == nil { err = errors.New("план устарел") }
		return false,err
	}
	names := map[string]bool{}
	for _, group := range current {
		for _, name := range group { names[name]=true }
	}
	if len(names)!=len(j.Moves) {
		return false,errors.New("набор архивов изменился после предпросмотра")
	}
	for _, m := range j.Moves {
		if !names[m.Original] || !regular(filepath.Join(folder,m.Original)) {
			return false,errors.New("набор архивов изменился после предпросмотра")
		}
	}
	b := backup(g)
	if exists(b) {
		return false, errors.New("сначала завершите предыдущую сессию")
	}
	fmt.Printf("  Контрольные суммы исходных VPK (%d файлов); дождитесь окончания чтения.\n", len(j.Moves))
	if err := fingerprintJournal(folder, &j); err != nil {
		return false, err
	}
	if err := os.Mkdir(b,0700); err != nil {
		return false,err
	}
	if err := writeJournal(b,j); err != nil {
		return false,fmt.Errorf("журнал не записан; архивы не перемещались: %w",err)
	}
	for _, m := range j.Moves {
		if err := moveNoReplace(filepath.Join(folder,m.Original),filepath.Join(b,m.Original)); err != nil {
			return true,err
		}
	}
	if err := marker(b,"stage.done"); err != nil {
		return true,err
	}
	for _, m := range j.Moves {
		if m.Link != "" {
			if err := os.Link(filepath.Join(b,m.Original),filepath.Join(folder,m.Link)); err != nil {
				return true,fmt.Errorf("не удалось создать жёсткую ссылку: %w",err)
			}
		}
	}
	return true,marker(b,"active.done")
}

func restore(g string) error {
	return withRecoveryLock(g,func() error { return restoreUnlocked(g) })
}
func restoreUnlocked(g string) error {
	b, err := recoveryFolder(g)
	if err != nil { return err }
	entries, err := os.ReadDir(b)
	if err != nil { return err }
	// An interruption immediately after journal removal may leave an empty
	// directory. Never remove a non-empty unrecognized recovery directory.
	if len(entries)==0 { return os.Remove(b) }
	j, err := loadJournal(g)
	if err != nil { return err }
	folder := filepath.Join(citadel(g),j.Folder)
	linksPending, err := preflightRestore(g,b,j)
	if err != nil { return err }
	if j.Schema == 0 {
		warn("Журнал старой версии: исходные SHA-256 отсутствуют; проверка содержимого невозможна.")
	}
	if err = os.Remove(filepath.Join(b,"active.done")); err != nil && !os.IsNotExist(err) { return err }
	if linksPending {
		for _,m := range j.Moves {
			if m.Link == "" { continue }
			p, original := filepath.Join(folder,m.Link),filepath.Join(b,m.Original)
			if exists(p) {
				if !regular(p) || !regular(original) || !same(p,original) {
					return fmt.Errorf("активный VPK изменён: %s",p)
				}
				if err = os.Remove(p); err != nil { return err }
			}
		}
		if err = marker(b,"links.cleared"); err != nil { return err }
	}
	for _,m := range j.Moves {
		src,dst := filepath.Join(b,m.Original),filepath.Join(folder,m.Original)
		if exists(src) {
			if err = moveNoReplace(src,dst); err != nil { return err }
		}
	}
	// The phase marker is removed before links.cleared; retries cannot
	// confuse already restored originals with active test links.
	for _,n := range []string{"stage.done","links.cleared"} {
		if err = os.Remove(filepath.Join(b,n)); err != nil && !os.IsNotExist(err) { return err }
	}
	tmp, journal := filepath.Join(b,"journal.tmp"),filepath.Join(b,"journal.json")
	if exists(tmp) {
		if !regular(tmp) || !same(tmp,journal) { return errors.New("неожиданный временный журнал") }
		if err = os.Remove(tmp); err != nil { return err }
	}
	if err = os.Remove(journal); err != nil { return err }
	return os.Remove(b)
}

func preflightRestore(g, b string, j Journal) (bool, error) {
	folder := filepath.Join(citadel(g),j.Folder)
	linksPending := exists(filepath.Join(b,"stage.done")) && !exists(filepath.Join(b,"links.cleared"))
	// Before changing anything, check every active link and every original.
	activeLinks := map[string]string{}
	if linksPending {
		for _, m := range j.Moves {
			if m.Link == "" { continue }
			p, original := filepath.Join(folder,m.Link),filepath.Join(b,m.Original)
			if exists(p) && (!regular(p) || !regular(original) || !same(p,original)) {
				return false, fmt.Errorf("активный VPK изменён; перезапись запрещена: %s",p)
			}
			activeLinks[strings.ToLower(m.Link)] = original
		}
	}
	for _,m := range j.Moves {
		src,dst := filepath.Join(b,m.Original),filepath.Join(folder,m.Original)
		if exists(src) {
			if !regular(src) { return false, fmt.Errorf("некорректный оригинал: %s",src) }
			if exists(dst) {
				if !regular(dst) { return false, fmt.Errorf("конфликт отката: %s",dst) }
				linked, ok := activeLinks[strings.ToLower(m.Original)]
				if !(ok && same(dst,linked)) && !same(src,dst) {
					return false, fmt.Errorf("конфликт отката, оригиналы сохранены: %s",dst)
				}
			}
		} else if !regular(dst) || linksPending {
			return false, fmt.Errorf("отсутствует оригинал: %s",m.Original)
		}
	}
	if err := verifyRecoveryFingerprints(folder,b,j); err != nil {
		return false,err
	}
	return linksPending,nil
}
