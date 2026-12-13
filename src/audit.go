package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type AuditArchive struct {
	File     string   `json:"file"`
	Entries  int      `json:"entries"`
	Checked  int      `json:"checked"`
	Issues   int      `json:"issues"`
	Examples []string `json:"examples,omitempty"`
}
type Audit struct {
	Version    string         `json:"version"`
	Created    string         `json:"created"`
	Mode       string         `json:"mode"`
	Archives   []AuditArchive `json:"archives"`
	ScanErrors []string       `json:"scan_errors,omitempty"`
	ElapsedMS int64 `json:"elapsed_ms"`
}

func (a *AuditArchive) issue(s string) {
	a.Issues++
	if len(a.Examples) < 15 {
		a.Examples = append(a.Examples, s)
	}
}
func auditArchive(p string, deep bool) AuditArchive {
	return auditArchiveBuffered(p,deep,make([]byte, diagnosticBufferSize))
}
func auditArchiveBuffered(p string, deep bool, buf []byte) AuditArchive {
	a := AuditArchive{File: p}
	if !regular(p) {
		a.issue("нестандартный файл или ссылка")
		return a
	}
	entries, e := readVPK(p)
	if e != nil {
		a.issue(e.Error())
		return a
	}
	a.Entries = len(entries)
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Archive != entries[j].Archive {
			return entries[i].Archive < entries[j].Archive
		}
		return entries[i].Offset < entries[j].Offset
	})
	var f *os.File
	var current string
	var size int64
	var openErr error
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	seen := map[string]bool{}
	for _, v := range entries {
		if seen[v.Path] {
			a.issue(v.Path + ": повторная запись в индексе")
		}
		seen[v.Path] = true
		var start, limit int64
		if v.Length > 0 {
			source := p
			if v.Archive == 0x7fff {
				start = v.DataStart
				limit = v.DataSize
			} else {
				if !strings.HasSuffix(strings.ToLower(p), "_dir.vpk") {
					a.issue(v.Path + ": невозможно определить часть VPK")
					continue
				}
				source = fmt.Sprintf("%s_%03d.vpk", p[:len(p)-8], v.Archive)
			}
			if current != source {
				if f != nil {
					f.Close()
					f = nil
				}
				current = source
				openErr = nil
				if !regular(source) {
					openErr = fmt.Errorf("нет доступной части %s", filepath.Base(source))
				} else {
					f, openErr = os.Open(source)
					if openErr == nil {
						var st os.FileInfo
						st, openErr = f.Stat()
						if openErr == nil {
							size = st.Size()
						}
					}
				}
			}
			if openErr != nil {
				a.issue(v.Path + ": " + openErr.Error())
				continue
			}
			if v.Archive != 0x7fff {
				limit = size
			}
			if limit < 0 || int64(v.Offset)+int64(v.Length) > limit || start+int64(v.Offset)+int64(v.Length) > size {
				a.issue(v.Path + ": данные выходят за пределы секции/части")
				continue
			}
		}
		if deep {
			h := crc32.NewIEEE()
			h.Write(v.Preload)
			if v.Length > 0 {
				if e = copyResource(h, f, start+int64(v.Offset), int64(v.Length), buf); e != nil {
					a.issue(v.Path + ": " + e.Error())
					continue
				}
			}
			if h.Sum32() != v.CRC {
				a.issue(fmt.Sprintf("%s: CRC32 %08x вместо %08x", v.Path, h.Sum32(), v.CRC))
				continue
			}
		}
		a.Checked++
	}
	return a
}
func auditGame(g string, deep bool) (a Audit) {
	started := time.Now()
	defer func(){ a.ElapsedMS=time.Since(started).Milliseconds() }()
	buf := make([]byte,diagnosticBufferSize)
	a = Audit{Version: version, Created: time.Now().Format(time.RFC3339), Mode: "bounds"}
	if deep {
		a.Mode = "crc32"
	}
	dirs, e := os.ReadDir(citadel(g))
	if e != nil {
		a.ScanErrors = append(a.ScanErrors, e.Error())
		return a
	}
	for _, d := range dirs {
		if !d.IsDir() || !addonName.MatchString(d.Name()) {
			continue
		}
		root := filepath.Join(citadel(g), d.Name())
		e = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				a.ScanErrors = append(a.ScanErrors, e.Error())
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".vpk") || shardFile.MatchString(d.Name()) {
				return nil
			}
			r := auditArchiveBuffered(p, deep, buf)
			r.File = relpath(g, p)
			a.Archives = append(a.Archives, r)
			fmt.Printf("  [%d] %s: %d/%d, замечаний %d\n", len(a.Archives), r.File, r.Checked, r.Entries, r.Issues)
			return nil
		})
		if e != nil {
			a.ScanErrors = append(a.ScanErrors, e.Error())
		}
	}
	return a
}
func saveJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(append(b, '\n'))
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}
func auditUI(g string, deep bool, out string) error {
	if exists(backup(g)) {
		return fmt.Errorf("сначала откатите временную раскладку")
	}
	if e := closed(); e != nil {
		return e
	}
	heading("ПРОВЕРКА ЦЕЛОСТНОСТИ МОДОВ")
	if deep {
		warn("CRC32 читает всё содержимое архивов. Это может занять время.")
	}
	a := auditGame(g, deep)
	var count, bad, entries int
	for _, v := range a.Archives {
		entries += v.Entries
		if v.Issues > 0 {
			bad++
			count += v.Issues
			warn(v.File)
			for _, m := range v.Examples {
				fmt.Println("    " + m)
			}
		}
	}
	for _, m := range a.ScanErrors {
		warn(m)
	}
	fmt.Printf("\n  Архивов: %d | Ресурсов: %d | Архивов с замечаниями: %d | Замечаний: %d | Ошибок обхода: %d\n", len(a.Archives), entries, bad, count, len(a.ScanErrors))
	fmt.Printf("  Время проверки: %s\n",time.Duration(a.ElapsedMS)*time.Millisecond)
	fmt.Println("  Целостность не доказывает совместимость с текущей версией игры.")
	if out != "" {
		if e := saveJSON(out, a); e != nil {
			return e
		}
		ok("Отчёт: " + out)
	}
	return nil
}

type ModRecord struct {
	Archive string `json:"archive"`
	Name    string `json:"name"`
	Detail  string `json:"detail"`
}

// This is a manual import of the displayed analysis, not a manager database integration.
func parseModReport(r io.Reader) (map[string][]ModRecord, error) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 1024*1024)
	m := map[string][]ModRecord{}
	var block []string
	flush := func() {
		if len(block) >= 2 {
			key := strings.ToLower(block[0])
			name := block[1]
			if !strings.HasPrefix(name, "Downloaded Mod (ID:") {
				detail := ""
				if len(block) >= 3 {
					detail = block[2]
				}
				m[key] = append(m[key], ModRecord{block[0], name, detail})
			}
		}
		block = nil
	}
	for s.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(s.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "Errors (") {
			flush()
			break
		}
		if strings.HasSuffix(strings.ToLower(line), ".vpk") && filepath.Base(line) == line && !strings.ContainsAny(line, `/\:`) {
			flush()
			block = []string{line}
			continue
		}
		if len(block) > 0 && len(block) < 3 {
			block = append(block, line)
		}
	}
	flush()
	return m, s.Err()
}
func modLookup(g, reportPath, folder string) error {
	if exists(backup(g)) {
		return fmt.Errorf("сначала откатите временную раскладку")
	}
	f, e := os.Open(strings.Trim(reportPath, `"`))
	if e != nil {
		return e
	}
	defer f.Close()
	m, e := parseModReport(f)
	if e != nil {
		return e
	}
	if len(m) == 0 {
		return fmt.Errorf("нет распознанных записей Local Addon Analysis")
	}
	ds, e := os.ReadDir(folder)
	if e != nil {
		return e
	}
	heading("СОПОСТАВЛЕНИЕ С ОТЧЁТОМ МЕНЕДЖЕРА")
	warn("Совпадение только по имени файла в выбранной папке; отчёт должен быть свежим. Не доказательство принадлежности.")
	n := 0
	for _, d := range ds {
		if !d.Type().IsRegular() {
			continue
		}
		if rs := m[strings.ToLower(d.Name())]; len(rs) > 0 {
			n++
			fmt.Println("  " + relpath(g, filepath.Join(folder, d.Name())))
			for _, v := range rs {
				fmt.Printf("    %s | %s\n", v.Name, v.Detail)
			}
			if len(rs) > 1 {
				warn("Неоднозначное соответствие")
			}
		}
	}
	fmt.Printf("  Совпавших имён: %d\n", n)
	return nil
}
