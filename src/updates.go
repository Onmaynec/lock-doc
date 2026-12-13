package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const snapshotSchema = 1
const snapshotLimit = 128 << 20

var buildPattern = regexp.MustCompile(`(?i)"buildid"\s+"([0-9]+)"`)

type ModState struct {
	SHA256    string   `json:"sha256"`
	Size      int64    `json:"size"`
	Resources []string `json:"resources,omitempty"`
}
type Snapshot struct {
	Schema  int                 `json:"schema"`
	Version string              `json:"version"`
	Created string              `json:"created"`
	Build   string              `json:"build,omitempty"`
	Mods    map[string]ModState `json:"mods"`
	Base    map[string][]string `json:"base"`
	Errors  []string            `json:"errors,omitempty"`
}
type UpdateFinding struct {
	Resource, Change string
	Archives         []string
}
type UpdateReport struct {
	BeforeBuild, AfterBuild, BeforeTime, AfterTime string
	Added, Removed, Modified                       []string
	Findings                                       []UpdateFinding
	Warnings                                       []string
}

func gameBuild(g string) string {
	p := filepath.Join(filepath.Dir(filepath.Dir(g)), "appmanifest_1422450.acf")
	if !regular(p) {
		return ""
	}
	f, e := os.Open(p)
	if e != nil {
		return ""
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 1<<20))
	if e != nil {
		return ""
	}
	m := buildPattern.FindSubmatch(b)
	if len(m) == 2 {
		return string(m[1])
	}
	return ""
}
func fileDigest(p string) (string, int64, error) {
	if !regular(p) {
		return "", 0, fmt.Errorf("необычный файл или ссылка: %s", p)
	}
	f, e := os.Open(p)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil {
		return "", 0, e
	}
	h := sha256.New()
	n, e := io.Copy(h, f)
	if e != nil {
		return "", 0, e
	}
	after, e := f.Stat()
	if e != nil {
		return "", 0, e
	}
	pathInfo, e := os.Lstat(p)
	if e != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(after,pathInfo) {
		return "", 0, fmt.Errorf("путь изменился во время чтения: %s", p)
	}
	if n != before.Size() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return "", 0, fmt.Errorf("файл изменился во время чтения: %s", p)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), n, nil
}
func captureSnapshot(g string) (Snapshot, error) {
	s := Snapshot{Schema: snapshotSchema, Version: version, Created: time.Now().UTC().Format(time.RFC3339), Build: gameBuild(g), Mods: map[string]ModState{}, Base: map[string][]string{}}
	if exists(backup(g)) {
		return s, fmt.Errorf("сначала завершите или откатите сессию восстановления")
	}
	if e := closed(); e != nil {
		return s, e
	}
	c := citadel(g)
	dirs, e := os.ReadDir(c)
	if e != nil {
		return s, e
	}
	addErr := func(p string, e error) { s.Errors = append(s.Errors, relpath(g, p)+": "+e.Error()) }
	baseCount := 0
	for _, d := range dirs {
		p := filepath.Join(c, d.Name())
		if d.IsDir() && addonName.MatchString(d.Name()) {
			e = filepath.WalkDir(p, func(q string, x os.DirEntry, err error) error {
				if err != nil {
					addErr(q, err)
					return nil
				}
				if x.Type()&os.ModeSymlink != 0 {
					addErr(q, fmt.Errorf("ссылка пропущена"))
					return nil
				}
				if x.IsDir() || !strings.HasSuffix(strings.ToLower(x.Name()), ".vpk") {
					return nil
				}
				hash, n, err := fileDigest(q)
				if err != nil {
					addErr(q, err)
					return nil
				}
				m := ModState{SHA256: hash, Size: n}
				if !shardFile.MatchString(x.Name()) {
					entries, err := readVPK(q)
					if err != nil {
						addErr(q, err)
					} else {
						seen := map[string]bool{}
						for _, v := range entries {
							if !seen[v.Path] {
								seen[v.Path] = true
								m.Resources = append(m.Resources, v.Path)
							}
						}
						sort.Strings(m.Resources)
					}
				}
				s.Mods[filepath.ToSlash(relpath(g, q))] = m
				return nil
			})
			if e != nil {
				addErr(p, e)
			}
		} else if strings.HasSuffix(strings.ToLower(d.Name()), "_dir.vpk") && !d.IsDir() {
			if !regular(p) {
				addErr(p, fmt.Errorf("ссылка или нестандартный архив"))
				continue
			}
			entries, err := readVPK(p)
			if err != nil {
				addErr(p, err)
				continue
			}
			baseCount++
			for _, v := range entries {
				s.Base[v.Path] = append(s.Base[v.Path], fmt.Sprintf("%08x:%d", v.CRC, uint64(v.Length)+uint64(len(v.Preload))))
			}
		}
	}
	for k := range s.Base {
		sort.Strings(s.Base[k])
	}
	if baseCount == 0 {
		s.Errors = append(s.Errors, "не найден читаемый базовый *_dir.vpk в citadel")
	}
	if gameBuild(g) != s.Build {
		return s, fmt.Errorf("сборка Steam изменилась во время снимка; повторите после обновления")
	}
	if exists(backup(g)) {
		return s, fmt.Errorf("во время снимка появилась сессия восстановления")
	}
	return s, nil
}
func loadSnapshot(p string) (Snapshot, error) {
	var s Snapshot
	if !regular(p) {
		return s, fmt.Errorf("не найден обычный файл снимка")
	}
	f, e := os.Open(p)
	if e != nil {
		return s, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, snapshotLimit+1))
	if e != nil {
		return s, e
	}
	if len(b) > snapshotLimit {
		return s, fmt.Errorf("снимок превышает 128 МиБ")
	}
	if e = json.Unmarshal(b, &s); e != nil {
		return s, e
	}
	if s.Schema != snapshotSchema || s.Mods == nil || s.Base == nil {
		return s, fmt.Errorf("неподдерживаемый формат снимка")
	}
	return s, nil
}
func compareSnapshots(a, b Snapshot) UpdateReport {
	r := UpdateReport{BeforeBuild: a.Build, AfterBuild: b.Build, BeforeTime: a.Created, AfterTime: b.Created}
	if a.Build == "" || b.Build == "" {
		r.Warnings = append(r.Warnings, "buildid неизвестен; факт обновления Steam не подтверждён")
	}
	if len(a.Errors)+len(b.Errors) > 0 {
		r.Warnings = append(r.Warnings, "есть ошибки чтения; сравнение неполное, отсутствующие записи могут быть недоступными, а не удалёнными")
	}
	for p, m := range b.Mods {
		old, found := a.Mods[p]
		if !found {
			r.Added = append(r.Added, p)
		} else if m.SHA256 != old.SHA256 || m.Size != old.Size {
			r.Modified = append(r.Modified, p)
		}
	}
	for p := range a.Mods {
		if _, found := b.Mods[p]; !found {
			r.Removed = append(r.Removed, p)
		}
	}
	owners := map[string][]string{}
	for p, m := range b.Mods {
		for _, v := range m.Resources {
			owners[v] = append(owners[v], p)
		}
	}
	// Never infer base deletion from a partial inventory.
	if len(a.Errors) == 0 && len(b.Errors) == 0 {
		for p, mods := range owners {
			old, had := a.Base[p]
			now, has := b.Base[p]
			change := ""
			if had && !has {
				change = "removed"
			} else if !had && has {
				change = "added"
			} else if had && has && strings.Join(old, "|") != strings.Join(now, "|") {
				change = "changed"
			}
			if change != "" {
				sort.Strings(mods)
				r.Findings = append(r.Findings, UpdateFinding{p, change, mods})
			}
		}
	}
	sort.Strings(r.Added)
	sort.Strings(r.Removed)
	sort.Strings(r.Modified)
	sort.Slice(r.Findings, func(i, j int) bool { return r.Findings[i].Resource < r.Findings[j].Resource })
	return r
}
func snapshotUI(g, out string) error {
	if out == "" {
		return fmt.Errorf("укажите новый файл снимка через -out")
	}
	heading("СНИМОК СОВМЕСТИМОСТИ")
	fmt.Println("  Чтение VPK и SHA-256 файлов модов; закройте менеджер и не обновляйте игру.")
	s, e := captureSnapshot(g)
	if e != nil {
		return e
	}
	encoded, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	if len(encoded)+1 > snapshotLimit {
		return fmt.Errorf("снимок превышает 128 МиБ")
	}
	if e = saveJSON(out, s); e != nil {
		return e
	}
	fmt.Printf("  Steam build: %s | файлов модов: %d | базовых ресурсов: %d\n", s.Build, len(s.Mods), len(s.Base))
	for _, w := range s.Errors {
		warn(w)
	}
	ok("Снимок сохранён: " + out)
	return nil
}
func updatesUI(g, baseline, out string) error {
	if baseline == "" {
		return fmt.Errorf("укажите снимок до обновления через -baseline")
	}
	a, e := loadSnapshot(baseline)
	if e != nil {
		return e
	}
	heading("СРАВНЕНИЕ ПОСЛЕ ОБНОВЛЕНИЯ")
	fmt.Println("  Чтение текущего состояния; не изменяйте моды во время проверки.")
	b, e := captureSnapshot(g)
	if e != nil {
		return e
	}
	r := compareSnapshots(a, b)
	fmt.Printf("  Steam build: %s → %s\n  Добавлено: %d | отсутствует: %d | изменено: %d\n  Пересечения с изменениями базы: %d\n", r.BeforeBuild, r.AfterBuild, len(r.Added), len(r.Removed), len(r.Modified), len(r.Findings))
	for _, w := range r.Warnings {
		warn(w)
	}
	for _, w := range b.Errors {
		warn(w)
	}
	for _, group := range []struct {
		label string
		paths []string
	}{{"Добавлено", r.Added}, {"Отсутствует", r.Removed}, {"Изменено", r.Modified}} {
		for i, p := range group.paths {
			if i == 40 {
				fmt.Println("  ... остальные пути в JSON")
				break
			}
			fmt.Printf("  %s: %s\n", group.label, p)
		}
	}
	for i, f := range r.Findings {
		if i == 40 {
			fmt.Println("  Остальные результаты доступны в JSON.")
			break
		}
		fmt.Printf("  %s [%s]\n", f.Resource, map[string]string{"added": "появился", "removed": "исчез", "changed": "изменился"}[f.Change])
		for _, p := range f.Archives {
			fmt.Println("    " + p)
		}
	}
	warn("Совпадения — признаки для проверки, не доказательство несовместимости. Файлы игры не изменены.")
	if out != "" {
		return saveJSON(out, r)
	}
	return nil
}
