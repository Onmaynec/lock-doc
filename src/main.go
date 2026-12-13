package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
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

const version = "0.1.0"
const backupName = "lockdoctor-recovery"

var numIndex = regexp.MustCompile(`(?i)^pak([0-9]+)_dir\.vpk$`)
var numFile = regexp.MustCompile(`(?i)^pak([0-9]+)_(dir|[0-9]+)\.vpk$`)
var shardFile = regexp.MustCompile(`(?i)_[0-9]{3,}\.vpk$`)
var addonName = regexp.MustCompile(`(?i)^addons[0-9]*$`)
var layoutPattern = regexp.MustCompile(`(?i)(panorama[\\/][a-z0-9_\\/.-]+\.(?:xml|js|css|vxml_c|vjs_c|vcss_c))`)
var libraryPattern = regexp.MustCompile(`(?i)"path"\s+"([^"]+)"`)
var installPattern = regexp.MustCompile(`(?i)"installdir"\s+"([^"]+)"`)
var stdin = bufio.NewReader(os.Stdin)

func ask(s string) string   { fmt.Print(s); v, _ := stdin.ReadString('\n'); return strings.TrimSpace(v) }
func yes(s string) bool     { return strings.EqualFold(ask(s+" [y/N]: "), "y") }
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
			n, _ := strconv.Atoi(ask("Select installation: "))
			if n > 0 && n <= len(a) {
				g = a[n-1]
			}
		}
	}
	if g == "" {
		g = ask("Deadlock installation folder (Steam > Browse local files): ")
	}
	g = strings.Trim(g, `"`)
	if g == "" {
		return "", errors.New("no game path")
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
		return "", errors.New("not a verified Windows Deadlock installation: " + p)
	}
	return p, nil
}

type Entry struct {
	Path    string
	Archive uint16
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
		return nil, errors.New("invalid VPK signature")
	}
	offset := int64(12)
	switch h[1] {
	case 1:
	case 2:
		offset = 28
	default:
		return nil, fmt.Errorf("unsupported VPK version %d", h[1])
	}
	if h[2] == 0 || h[2] > 64*1024*1024 || int64(h[2]) > s.Size()-offset {
		return nil, errors.New("invalid or oversized VPK tree")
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
				if binary.LittleEndian.Uint16(b[pos+16:]) != 0xffff {
					return nil, errors.New("invalid VPK entry terminator")
				}
				pos += 18
				if pre > len(b)-pos {
					return nil, io.ErrUnexpectedEOF
				}
				pos += pre
				path := name
				if ext != " " {
					path += "." + ext
				}
				if dir != " " {
					path = dir + "/" + path
				}
				out = append(out, Entry{strings.ToLower(strings.ReplaceAll(path, `\`, "/")), arch})
			}
		}
	}
	return out, nil
}
func targetFrom(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "hud_health"
	}
	if m := layoutPattern.FindString(s); m != "" {
		s = m
	}
	s = strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
	for _, pair := range [][2]string{{".xml", ".vxml_c"}, {".js", ".vjs_c"}, {".css", ".vcss_c"}} {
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
		return path == target
	}
	if strings.Contains(target, ".") {
		return filepath.Base(path) == target
	}
	return strings.Contains(filepath.Base(path), target)
}

type Hit struct {
	File  string
	Paths []string
}
type Result struct {
	Hits    []Hit
	Errors  []string
	Scanned int
	Gaps    []string
	UI      int
}

func scan(g, target string) Result {
	var r Result
	c := citadel(g)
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
			if !regular(p) {
				r.Errors = append(r.Errors, p+": nonregular or linked file skipped")
				return nil
			}
			entries, e := readVPK(p)
			if e != nil {
				r.Errors = append(r.Errors, p+": "+e.Error())
				return nil
			}
			r.Scanned++
			h := Hit{File: p}
			hasUI := false
			checked := map[uint16]bool{}
			for _, entry := range entries {
				if entry.Archive != 0x7fff && !checked[entry.Archive] && strings.HasSuffix(strings.ToLower(p), "_dir.vpk") {
					checked[entry.Archive] = true
					shard := fmt.Sprintf("%s_%03d.vpk", p[:len(p)-8], entry.Archive)
					if !regular(shard) {
						r.Errors = append(r.Errors, p+": missing or linked shard "+filepath.Base(shard))
					}
				}
				if strings.HasPrefix(entry.Path, "panorama/") {
					hasUI = true
				}
				if matches(entry.Path, target) && len(h.Paths) < 9 {
					h.Paths = append(h.Paths, entry.Path)
				}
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
	return r
}
func report(g, target string, r Result) {
	fmt.Printf("\nTarget: %s\nReadable indexes: %d | UI archives: %d | suspects: %d | read errors: %d\n", target, r.Scanned, r.UI, len(r.Hits), len(r.Errors))
	for i, h := range r.Hits {
		rel, _ := filepath.Rel(citadel(g), h.File)
		fmt.Printf("[%d] %s\n", i+1, rel)
		if target == "all" {
			continue
		}
		for j, p := range h.Paths {
			if j == 8 {
				fmt.Println("    ...")
				break
			}
			fmt.Println("    ", p)
		}
	}
	for _, e := range r.Errors {
		fmt.Println("READ ERROR:", e)
	}
	for _, e := range r.Gaps {
		fmt.Println("NUMBERING WARNING:", e)
	}
	if len(r.Hits) == 0 {
		fmt.Println("No matching resource found in readable indexes. This does not rule out a mod problem.")
	}
	fmt.Println("A match is a suspect, not proof. Nested profiles may not be active.")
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
			return nil, nil, fmt.Errorf("nonregular numbered VPK: %s", d.Name())
		}
		n, e := strconv.Atoi(a[1])
		if e != nil || n < 0 || n > 9999 {
			return nil, nil, fmt.Errorf("unsupported VPK number: %s", d.Name())
		}
		if q, ok := prefix[n]; ok && q != a[1] {
			return nil, nil, fmt.Errorf("ambiguous prefixes for VPK %d", n)
		}
		prefix[n] = a[1]
		m[n] = append(m[n], d.Name())
		if strings.EqualFold(a[2], "dir") {
			if idx[n] {
				return nil, nil, fmt.Errorf("duplicate VPK index %d", n)
			}
			idx[n] = true
		}
	}
	var nums []int
	for n := range m {
		if idx[n] {
			nums = append(nums, n)
		} else {
			return nil, nil, fmt.Errorf("orphan VPK shards: pak%02d", n)
		}
	}
	sort.Ints(nums)
	for i, n := range nums {
		if n != i+1 {
			return m, nums, fmt.Errorf("gap or nonstandard numbering: expected pak%02d, found pak%02d", i+1, n)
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
	c := citadel(g)
	abs, e := filepath.Abs(folder)
	if e != nil {
		return Journal{}, e
	}
	folder = abs
	if !inside(c, folder) || folder == c {
		return Journal{}, errors.New("folder outside citadel")
	}
	rel, _ := filepath.Rel(c, folder)
	parts := strings.Split(rel, string(os.PathSeparator))
	if !addonName.MatchString(parts[0]) {
		return Journal{}, errors.New("not an addon folder")
	}
	real, e := filepath.EvalSymlinks(folder)
	if e != nil || !strings.EqualFold(real, folder) {
		return Journal{}, errors.New("linked or inaccessible folder; refusing changes")
	}
	m, nums, e := numbered(folder)
	if e != nil {
		return Journal{}, e
	}
	skip := map[int]bool{}
	for _, p := range selected {
		if filepath.Dir(p) != folder {
			return Journal{}, errors.New("select archives from one folder only")
		}
		a := numIndex.FindStringSubmatch(filepath.Base(p))
		if len(a) == 0 {
			return Journal{}, errors.New("only numbered *_dir.vpk indexes can be isolated")
		}
		n, _ := strconv.Atoi(a[1])
		if len(m[n]) == 0 {
			return Journal{}, errors.New("selected index no longer exists")
		}
		skip[n] = true
	}
	if len(skip) == 0 {
		return Journal{}, errors.New("no selection")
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
		return j, errors.New("invalid recovery folder")
	}
	parts := strings.Split(j.Folder, string(os.PathSeparator))
	if !addonName.MatchString(parts[0]) || filepath.Clean(j.Folder) != j.Folder {
		return j, errors.New("invalid recovery folder")
	}
	real, e := filepath.EvalSymlinks(p)
	if e != nil || !strings.EqualFold(real, p) {
		return j, errors.New("recovery folder changed or linked")
	}
	real, e = filepath.EvalSymlinks(b)
	if e != nil || !strings.EqualFold(real, b) {
		return j, errors.New("recovery backup is linked")
	}
	seen := map[string]bool{}
	links := map[string]bool{}
	if len(j.Moves) == 0 {
		return j, errors.New("empty recovery plan")
	}
	for _, m := range j.Moves {
		if !numFile.MatchString(m.Original) || seen[strings.ToLower(m.Original)] || m.Link != "" && (!numFile.MatchString(m.Link) || links[strings.ToLower(m.Link)]) {
			return j, errors.New("invalid recovery filenames")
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
			return fmt.Errorf("unexpected file state: %s", src)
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
				return fmt.Errorf("hardlink failed: %w", e)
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
				return fmt.Errorf("live VPK changed; will not overwrite: %s", p)
			}
		}
		for _, m := range j.Moves {
			if m.Link != "" {
				p := filepath.Join(folder, m.Link)
				if exists(p) {
					if !same(p, filepath.Join(b, m.Original)) {
						return fmt.Errorf("live VPK changed: %s", p)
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
				return fmt.Errorf("restore conflict, originals retained: %s", dst)
			}
		} else if !regular(dst) {
			return fmt.Errorf("missing original: %s", m.Original)
		}
	}
	for _, m := range j.Moves {
		src, dst := filepath.Join(b, m.Original), filepath.Join(folder, m.Original)
		if exists(src) {
			if exists(dst) {
				return fmt.Errorf("restore conflict: %s", dst)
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
		return fmt.Errorf("cannot check processes: %w", e)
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
			return fmt.Errorf("close %s first", row[0])
		}
	}
	return nil
}
func isolate(g string, r Result) error {
	if exists(backup(g)) {
		return errors.New("a recovery session exists; restore it first")
	}
	if len(r.Hits) == 0 {
		return errors.New("no suspects selected")
	}
	s := ask("Suspect number(s), same folder (e.g. 1 or 1,2; Enter cancels): ")
	if s == "" {
		return nil
	}
	var selected []string
	for _, v := range strings.Split(s, ",") {
		n, e := strconv.Atoi(strings.TrimSpace(v))
		if e != nil || n < 1 || n > len(r.Hits) {
			return errors.New("invalid suspect number")
		}
		selected = append(selected, r.Hits[n-1].File)
	}
	j, e := plan(g, filepath.Dir(selected[0]), selected)
	if e != nil {
		return e
	}
	fmt.Printf("\nFolder: %s\nOriginal files retained: %d\n", j.Folder, len(j.Moves))
	for _, m := range j.Moves {
		if m.Link == "" {
			fmt.Println("Quarantine:", m.Original)
		}
	}
	fmt.Println("Retained packages will be renumbered in the same order using hardlinks. No game files or manager database are edited. Close game and mod manager; keep manager closed until restore. This is a temporary test, not a permanent manager uninstall.")
	if !yes("Apply temporary isolation?") {
		return nil
	}
	if e = closed(); e != nil {
		return e
	}
	if e = stage(g, j); e != nil {
		fmt.Println("Isolation failed:", e)
		if er := restore(g); er != nil {
			return fmt.Errorf("automatic rollback failed: %w; use Restore after resolving conflicts", er)
		}
		return errors.New("isolation failed; original files restored")
	}
	fmt.Println("Isolation active. Launch via Steam, not through the manager. Verify main menu AND other mods. Restore before changing mods in the manager.")
	return nil
}
func run() error {
	game := flag.String("game", "", "Deadlock installation path")
	target := flag.String("error", "", "resource or full error message")
	mode := flag.String("mode", "menu", "menu, scan, isolate, restore")
	flag.Parse()
	g, e := selectGame(*game)
	if e != nil {
		return e
	}
	fmt.Printf("LockDoctor %s | %s\n", version, g)
	if exists(backup(g)) {
		fmt.Println("RECOVERY SESSION EXISTS:", backup(g))
	}
	t := targetFrom(*target)
	switch *mode {
	case "scan":
		report(g, t, scan(g, t))
		return nil
	case "isolate":
		r := scan(g, t)
		report(g, t, r)
		return isolate(g, r)
	case "restore":
		if !yes("Restore original VPK filenames?") {
			return nil
		}
		if e = closed(); e != nil {
			return e
		}
		return restore(g)
	case "menu":
	default:
		return errors.New("unknown mode")
	}
	for {
		fmt.Println("\n1. Scan VPKs / find crash resource\n2. Scan and isolate suspect(s)\n3. Restore original mod files\n4. Launch Deadlock via Steam\n5. Exit")
		choice := ask("> ")
		switch choice {
		case "1", "2":
			v := ask("Resource / full fatal error (Enter = hud_health, panorama = all UI, all = all readable VPKs): ")
			if v == "" && *target != "" {
				v = *target
			}
			t = targetFrom(v)
			if strings.EqualFold(v, "panorama") {
				t = "panorama"
			}
			r := scan(g, t)
			report(g, t, r)
			if choice == "2" && len(r.Hits) > 0 {
				if e = isolate(g, r); e != nil {
					fmt.Println("ERROR:", e)
				}
			}
		case "3":
			if !exists(backup(g)) {
				fmt.Println("No recovery session.")
				continue
			}
			if yes("Restore original files?") {
				if e = closed(); e == nil {
					e = restore(g)
				}
				if e != nil {
					fmt.Println("ERROR:", e)
				} else {
					fmt.Println("Original files restored.")
				}
			}
		case "4":
			if exists(backup(g)) && !exists(filepath.Join(backup(g), "active.done")) {
				fmt.Println("Incomplete recovery session: restore before launching.")
				continue
			}
			if runtime.GOOS != "windows" {
				fmt.Println("Windows only.")
				continue
			}
			if e = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", "steam://rungameid/1422450").Start(); e != nil {
				fmt.Println("ERROR:", e)
			}
		case "5", "":
			return nil
		default:
			fmt.Println("Unknown choice.")
		}
	}
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", e)
		if len(os.Args) == 1 {
			ask("Press Enter to close...")
		}
		os.Exit(1)
	}
}
