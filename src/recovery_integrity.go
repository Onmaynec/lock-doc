package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const recoverySchema = 1

type RecoveryFingerprint struct {
	SHA256 string `json:"sha256"`
	Size int64 `json:"size"`
}

func validateRecoveryFingerprints(j Journal) error {
	if j.Schema == 0 && len(j.Fingerprints) == 0 {
		return nil // journals written before RC.2 remain recoverable
	}
	if j.Schema != recoverySchema || len(j.Fingerprints) != len(j.Moves) {
		return errors.New("неподдерживаемая или неполная схема контрольных сумм")
	}
	for _, m := range j.Moves {
		f, ok := j.Fingerprints[m.Original]
		decoded, err := hex.DecodeString(f.SHA256)
		if !ok || f.Size < 0 || err != nil || len(decoded) != 32 || f.SHA256 != strings.ToLower(f.SHA256) {
			return fmt.Errorf("некорректная контрольная сумма: %s", m.Original)
		}
	}
	return nil
}

// Capture before journal publication or any archive move. Hash each family
// member, including data shards. A fingerprint is evidence, not a byte backup.
func fingerprintJournal(folder string, j *Journal) error {
	fingerprints := make(map[string]RecoveryFingerprint, len(j.Moves))
	for _, m := range j.Moves {
		hash, size, err := fileDigest(filepath.Join(folder,m.Original))
		if err != nil { return err }
		fingerprints[m.Original] = RecoveryFingerprint{hash,size}
	}
	j.Schema = recoverySchema
	j.Fingerprints = fingerprints
	return validateRecoveryFingerprints(*j)
}

// At any supported phase, an original is either in backup or back under its
// original name. Structural preflight must run first, so an active alias is
// never mistaken for a restored original.
func verifyRecoveryFingerprints(folder,b string,j Journal) error {
	if j.Schema == 0 { return nil }
	for _, m := range j.Moves {
		p := filepath.Join(b,m.Original)
		if !exists(p) { p = filepath.Join(folder,m.Original) }
		hash,size,err := fileDigest(p)
		if err != nil { return fmt.Errorf("не удалось проверить оригинал %s: %w",m.Original,err) }
		want := j.Fingerprints[m.Original]
		if hash != want.SHA256 || size != want.Size {
			return fmt.Errorf("содержимое оригинала изменилось (SHA-256): %s; автоматический откат остановлен, файлы сохранены",m.Original)
		}
	}
	return nil
}

type RecoveryStatus struct {
	Version string `json:"version"`
	Phase string `json:"phase"`
	Files int `json:"files"`
	Schema int `json:"schema"`
	Integrity string `json:"integrity"`
	Error string `json:"error,omitempty"`
}

// Same structural and integrity checks as restore, but never changes VPK or
// phase markers. Cooperates with the operation lock to avoid reading mid-move.
func inspectRecovery(g string) (RecoveryStatus,error) {
	r := RecoveryStatus{Version:version,Phase:"unknown",Integrity:"not-checked"}
	err := withRecoveryLock(g,func() error {
		if !exists(backup(g)) {
			r.Phase = "none"
			return nil
		}
		b,err := recoveryFolder(g)
		if err != nil { return err }
		entries,err := os.ReadDir(b)
		if err != nil { return err }
		if len(entries)==0 {
			r.Phase = "empty"
			return nil
		}
		r.Phase = "interrupted"
		j,err := loadJournal(g)
		if err != nil { return err }
		r.Files,r.Schema = len(j.Moves),j.Schema
		if exists(filepath.Join(b,"active.done")) { r.Phase = "active" }
		if exists(filepath.Join(b,"links.cleared")) { r.Phase = "returning" }
		if _,err := preflightRestore(g,b,j); err != nil { return err }
		if j.Schema == 0 { r.Integrity = "legacy-unverified" } else { r.Integrity = "sha256-matched" }
		return nil
	})
	if err != nil { r.Error = err.Error() }
	return r,err
}

func recoveryStatusUI(g,out string) error {
	heading("СОСТОЯНИЕ ВОССТАНОВЛЕНИЯ")
	fmt.Println("  Проверка журнала и содержимого исходных архивов; это может занять время.")
	r,err := inspectRecovery(g)
	labels := map[string]string{"none":"нет сессии","empty":"пустая резервная папка","active":"активная сессия","interrupted":"незавершённая сессия","returning":"прерванный возврат","unknown":"не определено"}
	fmt.Printf("  Состояние: %s | файлов: %d | схема: %d\n", labels[r.Phase],r.Files,r.Schema)
	if r.Integrity == "sha256-matched" {
		ok("Исходные SHA-256 совпали на момент проверки.")
	} else if r.Integrity == "legacy-unverified" {
		warn("Старый журнал: проверка структуры прошла, исходные SHA-256 неизвестны.")
	}
	if err != nil { warn("Проверка остановлена. Не удаляйте резервную папку.") }
	fmt.Println("  Архивы и маркеры не изменены. Это не гарантия успешного будущего отката.")
	if out != "" {
		if saveErr := saveJSON(out,r); saveErr != nil { return saveErr }
		ok("Отчёт сохранён; проверьте его на личные пути перед отправкой.")
	}
	return err
}
