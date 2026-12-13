package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const version = "0.4.0"
const backupName = "lockdoctor-recovery"

var numIndex = regexp.MustCompile(`(?i)^pak([0-9]+)_dir\.vpk$`)
var numFile = regexp.MustCompile(`(?i)^pak([0-9]+)_(dir|[0-9]+)\.vpk$`)
var shardFile = regexp.MustCompile(`(?i)_[0-9]{3,}\.vpk$`)
var addonName = regexp.MustCompile(`(?i)^addons(?:[ ]?[0-9]+)?$`)
var layoutPattern = regexp.MustCompile(`(?i)((?:panorama|materials|models|particles|sounds|soundevents|scripts|resource|maps|fonts|shaders)[\\/][a-z0-9_\\/ .-]+\.(?:v[a-z0-9_]+|xml|js|css|png|wav|txt|json)(?:_c)?)`)
var libraryPattern = regexp.MustCompile(`(?i)"path"\s+"([^"]+)"`)
var installPattern = regexp.MustCompile(`(?i)"installdir"\s+"([^"]+)"`)
var stdin = bufio.NewReader(os.Stdin)

func ask(s string) string { fmt.Print(s); v, _ := stdin.ReadString('\n'); return strings.TrimSpace(v) }
func yes(s string) bool {
	v := strings.ToLower(ask(s + " [д/Н]: "))
	return v == "д" || v == "да" || v == "y" || v == "yes"
}
func exists(p string) bool  { _, e := os.Lstat(p); return e == nil }
func regular(p string) bool { s, e := os.Lstat(p); return e == nil && s.Mode().IsRegular() }
func inside(root, p string) bool {
	r, e := filepath.Rel(root, p)
	return e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(os.PathSeparator)) && !filepath.IsAbs(r)
}
func validGame(p string) bool {
	return regular(filepath.Join(p, "game", "citadel", "gameinfo.gi")) && regular(filepath.Join(p, "game", "bin", "win64", "deadlock.exe"))
}
func citadel(g string) string { return filepath.Join(g, "game", "citadel") }
func discover() []string {
	var steam, libs, out []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if p := os.Getenv(env); p != "" {
			steam = append(steam, filepath.Join(p, "Steam"))
		}
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{`HKCU\Software\Valve\Steam`, `HKLM\SOFTWARE\WOW6432Node\Valve\Steam`, `HKLM\SOFTWARE\Valve\Steam`} {
			for _, value := range []string{"SteamPath", "InstallPath"} {
				b, e := exec.Command("reg", "query", key, "/v", value).Output()
				if e == nil {
					for _, line := range strings.Split(string(b), "\n") {
						if i := strings.Index(line, "REG_SZ"); i >= 0 {
							steam = append(steam, strings.TrimSpace(line[i+6:]))
						}
					}
				}
			}
		}
	}
	for _, s := range steam {
		libs = append(libs, s)
		b, e := os.ReadFile(filepath.Join(s, "steamapps", "libraryfolders.vdf"))
		if e == nil {
			for _, m := range libraryPattern.FindAllStringSubmatch(string(b), -1) {
				libs = append(libs, strings.ReplaceAll(m[1], `\\`, `\`))
			}
		}
	}
	seen := map[string]bool{}
	for _, l := range libs {
		name := "Deadlock"
		if b, e := os.ReadFile(filepath.Join(l, "steamapps", "appmanifest_1422450.acf")); e == nil {
			if m := installPattern.FindStringSubmatch(string(b)); len(m) > 0 {
				name = m[1]
			}
		}
		p := filepath.Clean(filepath.Join(l, "steamapps", "common", name))
		k := strings.ToLower(p)
		if !seen[k] && validGame(p) {
			out = append(out, p)
			seen[k] = true
		}
	}
	return out
}
func selectGame(g string) (string, error) {
	if g == "" {
		a := discover()
		if len(a) == 1 {
			g = a[0]
		} else if len(a) > 1 {
			for i, p := range a {
				fmt.Printf("%d. %s\n", i+1, p)
			}
			n, _ := strconv.Atoi(ask("Выберите установку: "))
			if n > 0 && n <= len(a) {
				g = a[n-1]
			}
		}
	}
	if g == "" {
		g = ask("Папка Deadlock (Steam → Просмотреть локальные файлы): ")
	}
	g = strings.Trim(g, `"`)
	if g == "" {
		return "", errors.New("путь к игре не указан")
	}
	p, e := filepath.Abs(g)
	if e != nil {
		return "", e
	}
	p, e = filepath.EvalSymlinks(p)
	if e != nil {
		return "", e
	}
	if !validGame(p) {
		return "", errors.New("не найдена установка Deadlock для Windows: " + p)
	}
	return p, nil
}

type Entry struct {
	Path      string
	Archive   uint16
	CRC       uint32
	Offset    uint32
	Length    uint32
	Preload   []byte
	DataStart int64
	DataSize  int64
}

func readVPK(p string) ([]Entry, error) {
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil {
		return nil, e
	}
	var h [3]uint32
	if e = binary.Read(f, binary.LittleEndian, &h); e != nil {
		return nil, e
	}
	if h[0] != 0x55aa1234 {
		return nil, errors.New("неверная сигнатура VPK")
	}
	offset := int64(12)
	var dataSize int64 = s.Size() - offset - int64(h[2])
	switch h[1] {
	case 1:
	case 2:
		offset = 28
		var sections [4]uint32
		if e = binary.Read(f, binary.LittleEndian, &sections); e != nil {
			return nil, e
		}
		dataSize = int64(sections[0])
		var total int64 = offset + int64(h[2])
		for _, size := range sections {
			total += int64(size)
		}
		if total > s.Size() {
			return nil, errors.New("секции VPK выходят за границы файла")
		}
	default:
		return nil, fmt.Errorf("неподдерживаемая версия VPK %d", h[1])
	}
	if h[2] == 0 || h[2] > 64*1024*1024 || int64(h[2]) > s.Size()-offset {
		return nil, errors.New("некорректный или слишком большой индекс VPK")
	}
	if _, e = f.Seek(offset, io.SeekStart); e != nil {
		return nil, e
	}
	b := make([]byte, int(h[2]))
	if _, e = io.ReadFull(f, b); e != nil {
		return nil, e
	}
	pos := 0
	str := func() (string, error) {
		if pos >= len(b) {
			return "", io.ErrUnexpectedEOF
		}
		i := bytes.IndexByte(b[pos:], 0)
		if i < 0 {
			return "", io.ErrUnexpectedEOF
		}
		v := string(b[pos : pos+i])
		pos += i + 1
		return v, nil
	}
	var out []Entry
	for {
		ext, e := str()
		if e != nil {
			return nil, e
		}
		if ext == "" {
			break
		}
		for {
			dir, e := str()
			if e != nil {
				return nil, e
			}
			if dir == "" {
				break
			}
			for {
				name, e := str()
				if e != nil {
					return nil, e
				}
				if name == "" {
					break
				}
				if len(b)-pos < 18 {
					return nil, io.ErrUnexpectedEOF
				}
				pre := int(binary.LittleEndian.Uint16(b[pos+4:]))
				arch := binary.LittleEndian.Uint16(b[pos+6:])
				crc := binary.LittleEndian.Uint32(b[pos:])
				entryOffset := binary.LittleEndian.Uint32(b[pos+8:])
				entryLength := binary.LittleEndian.Uint32(b[pos+12:])
				if binary.LittleEndian.Uint16(b[pos+16:]) != 0xffff {
					return nil, errors.New("некорректный конец записи VPK")
				}
				pos += 18
				if pre > len(b)-pos {
					return nil, io.ErrUnexpectedEOF
				}
				preload := b[pos : pos+pre]
				pos += pre
				path := name
				if ext != " " {
					path += "." + ext
				}
				if dir != " " {
					path = dir + "/" + path
				}
				out = append(out, Entry{Path: strings.ToLower(strings.ReplaceAll(path, `\`, "/")), Archive: arch, CRC: crc, Offset: entryOffset, Length: entryLength, Preload: preload, DataStart: offset + int64(h[2]), DataSize: dataSize})
			}
		}
	}
	return out, nil
}
func targetFrom(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "all"
	}
	if m := layoutPattern.FindString(s); m != "" {
		s = m
	}
	s = strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
	for _, pair := range [][2]string{{".xml", ".vxml_c"}, {".js", ".vjs_c"}, {".css", ".vcss_c"}, {".vmdl", ".vmdl_c"}, {".vmat", ".vmat_c"}, {".vtex", ".vtex_c"}, {".vpcf", ".vpcf_c"}, {".vsnd", ".vsnd_c"}, {".vdata", ".vdata_c"}} {
		if strings.HasSuffix(s, pair[0]) {
			return strings.TrimSuffix(s, pair[0]) + pair[1]
		}
	}
	return s
}
func matches(path, target string) bool {
	if target == "all" {
		return true
	}
	if target == "panorama" {
		return strings.HasPrefix(path, "panorama/")
	}
	if strings.Contains(target, "/") {
		return path == target || path+"_c" == target || path == target+"_c"
	}
	if strings.Contains(target, ".") {
		return filepath.Base(path) == target || filepath.Base(path)+"_c" == target || filepath.Base(path) == target+"_c"
	}
	return strings.Contains(filepath.Base(path), target)
}

type Hit struct {
	File  string
	Paths []string
}
type Result struct {
	Hits       []Hit
	Errors     []string
	Scanned    int
	Gaps       []string
	UI         int
	Broken     []Hit
	Collisions []Collision
	Total      int
}

func scan(g, target string) Result {
	var r Result
	c := citadel(g)
	owners := map[string][]string{}
	dirs, e := os.ReadDir(c)
	if e != nil {
		r.Errors = append(r.Errors, e.Error())
		return r
	}
	for _, d := range dirs {
		if !d.IsDir() || !addonName.MatchString(d.Name()) {
			continue
		}
		root := filepath.Join(c, d.Name())
		e = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				r.Errors = append(r.Errors, p+": "+err.Error())
				return nil
			}
			if d.IsDir() {
				if _, _, e := numbered(p); e != nil {
					r.Gaps = append(r.Gaps, p+": "+e.Error())
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(p), ".vpk") || shardFile.MatchString(d.Name()) {
				return nil
			}
			r.Total++
			if !regular(p) {
				r.Broken = append(r.Broken, Hit{File: p})
				r.Errors = append(r.Errors, p+": пропущен нестандартный файл или ссылка")
				return nil
			}
			entries, e := readVPK(p)
			if e != nil {
				r.Broken = append(r.Broken, Hit{File: p})
				r.Errors = append(r.Errors, p+": "+e.Error())
				return nil
			}
			r.Scanned++
			h := Hit{File: p}
			hasUI := false
			checked := map[uint16]bool{}
			bad := false
			seenPaths := map[string]bool{}
			for _, entry := range entries {
				if !seenPaths[entry.Path] {
					seenPaths[entry.Path] = true
					k := filepath.Dir(p) + "\x00" + entry.Path
					owners[k] = append(owners[k], p)
				}
				if entry.Archive != 0x7fff && !checked[entry.Archive] && strings.HasSuffix(strings.ToLower(p), "_dir.vpk") {
					checked[entry.Archive] = true
					shard := fmt.Sprintf("%s_%03d.vpk", p[:len(p)-8], entry.Archive)
					if !regular(shard) {
						bad = true
						r.Errors = append(r.Errors, p+": нет части архива или обнаружена ссылка: "+filepath.Base(shard))
					}
				}
				if strings.HasPrefix(entry.Path, "panorama/") {
					hasUI = true
				}
				if matches(entry.Path, target) && len(h.Paths) < 9 {
					h.Paths = append(h.Paths, entry.Path)
				}
			}
			if bad {
				r.Broken = append(r.Broken, Hit{File: p})
			}
			if hasUI {
				r.UI++
			}
			if len(h.Paths) > 0 || target == "all" {
				r.Hits = append(r.Hits, h)
			}
			return nil
		})
		if e != nil {
			r.Errors = append(r.Errors, e.Error())
		}
	}
	if target == "all" {
		seen := map[string]bool{}
		for _, h := range r.Hits {
			seen[h.File] = true
		}
		for _, h := range r.Broken {
			if !seen[h.File] {
				r.Hits = append(r.Hits, h)
				seen[h.File] = true
			}
		}
	}
	for k, v := range owners {
		if len(v) > 1 {
			r.Collisions = append(r.Collisions, Collision{strings.SplitN(k, "\x00", 2)[1], v})
		}
	}
	sort.Slice(r.Collisions, func(i, j int) bool {
		a, b := r.Collisions[i], r.Collisions[j]
		if a.Path == b.Path {
			return a.Files[0] < b.Files[0]
		}
		return a.Path < b.Path
	})
	return r
}

// Numbered archives are treated as a family: index and all associated data shards.
func numbered(dir string) (map[int][]string, []int, error) {
	ds, e := os.ReadDir(dir)
	if e != nil {
		return nil, nil, e
	}
	m := map[int][]string{}
	idx := map[int]bool{}
	prefix := map[int]string{}
	for _, d := range ds {
		a := numFile.FindStringSubmatch(d.Name())
		if len(a) == 0 {
			continue
		}
		if !d.Type().IsRegular() {
			return nil, nil, fmt.Errorf("нестандартный файл VPK: %s", d.Name())
		}
		n, e := strconv.Atoi(a[1])
		if e != nil || n < 0 || n > 9999 {
			return nil, nil, fmt.Errorf("неподдерживаемый номер VPK: %s", d.Name())
		}
		if q, ok := prefix[n]; ok && q != a[1] {
			return nil, nil, fmt.Errorf("неоднозначные префиксы VPK %d", n)
		}
		prefix[n] = a[1]
		m[n] = append(m[n], d.Name())
		if strings.EqualFold(a[2], "dir") {
			if idx[n] {
				return nil, nil, fmt.Errorf("дублирующийся индекс VPK %d", n)
			}
			idx[n] = true
		}
	}
	var nums []int
	for n := range m {
		if idx[n] {
			nums = append(nums, n)
		} else {
			return nil, nil, fmt.Errorf("части без индекса: pak%02d", n)
		}
	}
	sort.Ints(nums)
	for i, n := range nums {
		if n != i+1 {
			return m, nums, fmt.Errorf("пропуск нумерации: ожидался pak%02d, найден pak%02d", i+1, n)
		}
	}
	return m, nums, nil
}

type Move struct {
	Original string `json:"original"`
	Link     string `json:"link,omitempty"`
}
type Journal struct {
	Folder string `json:"folder"`
	Moves  []Move `json:"moves"`
}

func plan(g, folder string, selected []string) (Journal, error) {
	return planWithGaps(g, folder, selected, false)
}
func planWithGaps(g, folder string, selected []string, allowGaps bool) (Journal, error) {
	c := citadel(g)
	abs, e := filepath.Abs(folder)
	if e != nil {
		return Journal{}, e
	}
	folder = abs
	if !inside(c, folder) || folder == c {
		return Journal{}, errors.New("папка вне citadel")
	}
	rel, _ := filepath.Rel(c, folder)
	parts := strings.Split(rel, string(os.PathSeparator))
	if !addonName.MatchString(parts[0]) {
		return Journal{}, errors.New("не папка addons")
	}
	real, e := filepath.EvalSymlinks(folder)
	if e != nil || !strings.EqualFold(real, folder) {
		return Journal{}, errors.New("папка недоступна или является ссылкой; изменения запрещены")
	}
	m, nums, e := numbered(folder)
	if e != nil && !(allowGaps && m != nil && len(nums) > 0) {
		return Journal{}, e
	}
	skip := map[int]bool{}
	for _, p := range selected {
		if filepath.Dir(p) != folder {
			return Journal{}, errors.New("выберите архивы из одной папки")
		}
		a := numIndex.FindStringSubmatch(filepath.Base(p))
		if len(a) == 0 {
			return Journal{}, errors.New("можно изолировать только пронумерованные *_dir.vpk")
		}
		n, _ := strconv.Atoi(a[1])
		if len(m[n]) == 0 {
			return Journal{}, errors.New("выбранный индекс больше не существует")
		}
		skip[n] = true
	}
	if len(skip) == 0 && !allowGaps {
		return Journal{}, errors.New("ничего не выбрано")
	}
	j := Journal{Folder: rel}
	next := 1
	for _, n := range nums {
		for _, name := range m[n] {
			mv := Move{Original: name}
			if !skip[n] {
				a := numFile.FindStringSubmatch(name)
				mv.Link = fmt.Sprintf("pak%02d_%s.vpk", next, strings.ToLower(a[2]))
			}
			j.Moves = append(j.Moves, mv)
		}
		if !skip[n] {
			next++
		}
	}
	return j, nil
}
func backup(g string) string { return filepath.Join(citadel(g), backupName) }
func writeJournal(b string, j Journal) error {
	data, e := json.MarshalIndent(j, "", "  ")
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(b, "journal.json"), data, 0600)
}
func marker(b, name string) error { return os.WriteFile(filepath.Join(b, name), []byte("1"), 0600) }
func loadJournal(g string) (Journal, error) {
	var j Journal
	b := backup(g)
	data, e := os.ReadFile(filepath.Join(b, "journal.json"))
	if e != nil {
		return j, e
	}
	if e = json.Unmarshal(data, &j); e != nil {
		return j, e
	}
	p := filepath.Join(citadel(g), j.Folder)
	if !inside(citadel(g), p) || filepath.IsAbs(j.Folder) || j.Folder == "." {
		return j, errors.New("некорректная папка восстановления")
	}
	parts := strings.Split(j.Folder, string(os.PathSeparator))
	if !addonName.MatchString(parts[0]) || filepath.Clean(j.Folder) != j.Folder {
		return j, errors.New("некорректная папка восстановления")
	}
	real, e := filepath.EvalSymlinks(p)
	if e != nil || !strings.EqualFold(real, p) {
		return j, errors.New("папка восстановления изменена или является ссылкой")
	}
	real, e = filepath.EvalSymlinks(b)
	if e != nil || !strings.EqualFold(real, b) {
		return j, errors.New("резервная папка является ссылкой")
	}
	seen := map[string]bool{}
	links := map[string]bool{}
	if len(j.Moves) == 0 {
		return j, errors.New("пустой план восстановления")
	}
	for _, m := range j.Moves {
		if !numFile.MatchString(m.Original) || seen[strings.ToLower(m.Original)] || m.Link != "" && (!numFile.MatchString(m.Link) || links[strings.ToLower(m.Link)]) {
			return j, errors.New("некорректные имена файлов восстановления")
		}
		seen[strings.ToLower(m.Original)] = true
		if m.Link != "" {
			links[strings.ToLower(m.Link)] = true
		}
	}
	return j, nil
}
func stage(g string, j Journal) error {
	b := backup(g)
	if e := os.Mkdir(b, 0700); e != nil {
		return e
	}
	if e := writeJournal(b, j); e != nil {
		return e
	}
	folder := filepath.Join(citadel(g), j.Folder)
	for _, m := range j.Moves {
		src, dst := filepath.Join(folder, m.Original), filepath.Join(b, m.Original)
		if !regular(src) || exists(dst) {
			return fmt.Errorf("неожиданное состояние файла: %s", src)
		}
		if e := os.Rename(src, dst); e != nil {
			return e
		}
	}
	if e := marker(b, "stage.done"); e != nil {
		return e
	}
	for _, m := range j.Moves {
		if m.Link != "" {
			if e := os.Link(filepath.Join(b, m.Original), filepath.Join(folder, m.Link)); e != nil {
				return fmt.Errorf("не удалось создать жёсткую ссылку: %w", e)
			}
		}
	}
	return marker(b, "active.done")
}
func same(a, b string) bool {
	x, e := os.Stat(a)
	if e != nil {
		return false
	}
	y, e := os.Stat(b)
	return e == nil && os.SameFile(x, y)
}
func restore(g string) error {
	b := backup(g)
	j, e := loadJournal(g)
	if e != nil {
		return e
	}
	folder := filepath.Join(citadel(g), j.Folder)
	if e = os.Remove(filepath.Join(b, "active.done")); e != nil && !os.IsNotExist(e) {
		return e
	}
	if exists(filepath.Join(b, "stage.done")) && !exists(filepath.Join(b, "links.cleared")) {
		for _, m := range j.Moves {
			if m.Link == "" {
				continue
			}
			p := filepath.Join(folder, m.Link)
			if exists(p) && (!regular(p) || !same(p, filepath.Join(b, m.Original))) {
				return fmt.Errorf("активный VPK изменён; перезапись запрещена: %s", p)
			}
		}
		for _, m := range j.Moves {
			if m.Link != "" {
				p := filepath.Join(folder, m.Link)
				if exists(p) {
					if !same(p, filepath.Join(b, m.Original)) {
						return fmt.Errorf("активный VPK изменён: %s", p)
					}
					if e = os.Remove(p); e != nil {
						return e
					}
				}
			}
		}
		if e = marker(b, "links.cleared"); e != nil {
			return e
		}
	}
	for _, m := range j.Moves {
		src, dst := filepath.Join(b, m.Original), filepath.Join(folder, m.Original)
		if exists(src) {
			if !regular(src) || exists(dst) {
				return fmt.Errorf("конфликт отката, оригиналы сохранены: %s", dst)
			}
		} else if !regular(dst) {
			return fmt.Errorf("отсутствует оригинал: %s", m.Original)
		}
	}
	for _, m := range j.Moves {
		src, dst := filepath.Join(b, m.Original), filepath.Join(folder, m.Original)
		if exists(src) {
			if exists(dst) {
				return fmt.Errorf("конфликт отката: %s", dst)
			}
			if e = os.Rename(src, dst); e != nil {
				return e
			}
		}
	}
	for _, n := range []string{"stage.done", "links.cleared"} {
		if e = os.Remove(filepath.Join(b, n)); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	if e = os.Remove(filepath.Join(b, "journal.json")); e != nil {
		return e
	}
	return os.Remove(b)
}
func closed() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	data, e := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if e != nil {
		return fmt.Errorf("не удалось проверить процессы: %w", e)
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		return e
	}
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		n := strings.ToLower(row[0])
		if n == "deadlock.exe" || n == "project8.exe" || strings.Contains(n, "deadlock") && strings.Contains(n, "manager") {
			return fmt.Errorf("сначала закройте %s", row[0])
		}
	}
	return nil
}
func main() {
	initConsole()
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", e)
		if len(os.Args) == 1 {
			ask("Нажмите Enter для выхода…")
		}
		os.Exit(1)
	}
}
