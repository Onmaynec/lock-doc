package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type ResourceCopy struct {
	File  string `json:"file"`
	CRC   uint32 `json:"crc32"`
	Size  uint64 `json:"size"`
	SHA   string `json:"sha256,omitempty"`
	Error string `json:"error,omitempty"`
	entry Entry
}
type ResourceConflict struct {
	Folder string         `json:"folder"`
	Path   string         `json:"path"`
	Kind   string         `json:"kind"`
	Copies []ResourceCopy `json:"copies"`
}
type ConflictReport struct {
	Version   string             `json:"version"`
	Mode      string             `json:"mode"`
	Archives  int                `json:"archives"`
	Readable  int                `json:"readable"`
	Resources int                `json:"resources"`
	Conflicts []ResourceConflict `json:"overlaps"`
	Errors    []string           `json:"errors,omitempty"`
	ElapsedMS int64 `json:"elapsed_ms"`
}

// Hash the actual bytes of a resource, including preload bytes, without extracting files.
func resourceHash(p string, e Entry) (string, error) {
	return resourceHashBuffered(p,e,make([]byte,diagnosticBufferSize))
}
func resourceHashBuffered(p string, e Entry, buf []byte) (string, error) {
	h, c := sha256.New(), crc32.NewIEEE()
	w := io.MultiWriter(h, c)
	if err := writeResourcePreload(w,p,e,buf); err != nil { return "",err }
	if e.Length > 0 {
		source, start, limit := p, e.DataStart, e.DataSize
		if e.Archive != 0x7fff {
			if !strings.HasSuffix(strings.ToLower(p), "_dir.vpk") {
				return "", fmt.Errorf("неизвестное имя части VPK")
			}
			source = fmt.Sprintf("%s_%03d.vpk", p[:len(p)-8], e.Archive)
			start = 0
		}
		if !regular(source) {
			return "", fmt.Errorf("часть VPK отсутствует или недоступна: %s", filepath.Base(source))
		}
		f, err := os.Open(source)
		if err != nil {
			return "", err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return "", err
		}
		if e.Archive != 0x7fff {
			limit = st.Size()
		}
		end := int64(e.Offset) + int64(e.Length)
		if start < 0 || end > limit || start+end > st.Size() {
			return "", fmt.Errorf("ресурс вне границ VPK")
		}
		if err = copyResource(w,f,start+int64(e.Offset),int64(e.Length),buf); err != nil {
			return "", err
		}
	}
	if c.Sum32() != e.CRC {
		return "", fmt.Errorf("контрольная сумма CRC32 не совпадает")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func classifyCopies(c []ResourceCopy, deep bool) string {
	seen := map[string]bool{}
	for _, v := range c {
		if v.Error != "" || deep && v.SHA == "" {
			return "unknown"
		}
		if deep {
			seen[v.SHA] = true
		} else {
			seen[fmt.Sprintf("%08x:%d", v.CRC, v.Size)] = true
		}
	}
	if deep {
		if len(seen) == 1 {
			return "identical"
		}
		return "different"
	}
	if len(seen) == 1 {
		return "likely_identical"
	}
	return "likely_different"
}
func conflictScan(g string, deep bool) (r ConflictReport) {
	started:=time.Now()
	defer func(){r.ElapsedMS=time.Since(started).Milliseconds()}()
	buf:=make([]byte,diagnosticBufferSize)
	r = ConflictReport{Version: version, Mode: "index"}
	if deep {
		r.Mode = "sha256"
	}
	base := citadel(g)
	ds, err := os.ReadDir(base)
	if err != nil {
		r.Errors = append(r.Errors, err.Error())
		return r
	}
	// Only compare archives within the same directory. Inactive profiles are not merged.
	groups := map[string][]ResourceCopy{}
	for _, d := range ds {
		if !d.IsDir() || !addonName.MatchString(d.Name()) {
			continue
		}
		err = filepath.WalkDir(filepath.Join(base, d.Name()), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				r.Errors = append(r.Errors, p+": "+err.Error())
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".vpk") || shardFile.MatchString(d.Name()) {
				return nil
			}
			r.Archives++
			if !regular(p) {
				r.Errors = append(r.Errors, relpath(g, p)+": нестандартный файл")
				return nil
			}
			es, e := readVPK(p)
			if e != nil {
				r.Errors = append(r.Errors, relpath(g, p)+": "+e.Error())
				return nil
			}
			r.Readable++
			local := map[string]ResourceCopy{}
			for _, v := range es {
				r.Resources++
				if prev, ok := local[v.Path]; ok {
					prev.Error = "повторная запись в индексе"
					local[v.Path] = prev
					continue
				}
				copyInfo := ResourceCopy{File: relpath(g, p), CRC: v.CRC, Size: uint64(v.Length) + uint64(len(v.Preload))}
				if deep {
					v.Preload = nil // keep only offsets, read preload for actual overlaps
					copyInfo.entry = v
				}
				local[v.Path] = copyInfo
			}
			for path, v := range local {
				if v.Error != "" {
					r.Errors = append(r.Errors, v.File+": "+path+": "+v.Error)
				}
				k := relpath(g, filepath.Dir(p)) + "\x00" + path
				groups[k] = append(groups[k], v)
			}
			return nil
		})
		if err != nil {
			r.Errors = append(r.Errors, err.Error())
		}
	}
	for k, cs := range groups {
		if len(cs) < 2 {
			continue
		}
		parts := strings.SplitN(k, "\x00", 2)
		if deep {
			for i := range cs {
				if cs[i].Error != "" {
					continue
				}
				h, e := resourceHashBuffered(filepath.Join(base, cs[i].File), cs[i].entry,buf)
				if e != nil {
					cs[i].Error = e.Error()
				} else {
					cs[i].SHA = h
				}
			}
		}
		for i := range cs {
			cs[i].entry = Entry{}
		}
		r.Conflicts = append(r.Conflicts, ResourceConflict{Folder: parts[0], Path: parts[1], Kind: classifyCopies(cs, deep), Copies: cs})
	}
	sort.Slice(r.Conflicts, func(i, j int) bool {
		a, b := r.Conflicts[i], r.Conflicts[j]
		if a.Kind != b.Kind {
			return conflictRank(a.Kind) < conflictRank(b.Kind)
		}
		if a.Folder != b.Folder {
			return a.Folder < b.Folder
		}
		return a.Path < b.Path
	})
	return r
}
func conflictRank(k string) int {
	switch k {
	case "unknown":
		return 0
	case "different", "likely_different":
		return 1
	default:
		return 2
	}
}
func conflictLabel(k string) string {
	switch k {
	case "unknown":
		return "не удалось сравнить"
	case "different":
		return "разное содержимое (SHA-256)"
	case "identical":
		return "одинаковые данные (SHA-256)"
	case "likely_different":
		return "различаются CRC/размер"
	default:
		return "совпадают CRC/размер (не доказано)"
	}
}
func conflictUI(g string, deep bool, out string) error {
	if e := ensureIdle(g); e != nil {
		return e
	}
	heading("АНАЛИЗ КОНФЛИКТОВ РЕСУРСОВ")
	if deep {
		fmt.Println("  Чтение содержимого пересекающихся ресурсов и проверка CRC32…")
	} else {
		fmt.Println("  Быстрое сравнение индексов VPK…")
	}
	r := conflictScan(g, deep)
	counts := map[string]int{}
	for _, v := range r.Conflicts {
		counts[v.Kind]++
	}
	fmt.Printf("  Архивы: %d/%d | Записи: %d | Пересечения: %d\n", r.Readable, r.Archives, r.Resources, len(r.Conflicts))
	for _, k := range []string{"unknown", "different", "likely_different", "identical", "likely_identical"} {
		if counts[k] > 0 {
			fmt.Printf("  %s: %d\n", conflictLabel(k), counts[k])
		}
	}
	for i, v := range r.Conflicts {
		if i == 20 {
			fmt.Printf("  … ещё %d (полный список в JSON)\n", len(r.Conflicts)-i)
			break
		}
		fmt.Printf("\n  %s / %s — %s\n", v.Folder, v.Path, conflictLabel(v.Kind))
		for _, c := range v.Copies {
			fmt.Printf("    ↳ %s | %08x | %d байт\n", c.File, c.CRC, c.Size)
			if c.Error != "" {
				warn(c.Error)
			}
		}
	}
	for _, e := range r.Errors {
		warn(e)
	}
	fmt.Printf("  Время сравнения: %s\n",time.Duration(r.ElapsedMS)*time.Millisecond)
	warn("Разные ресурсы могут быть намеренными заменами. Сравнение только внутри папок; активность профилей и приоритет загрузки не определяются.")
	if out != "" {
		if e := saveJSON(out, r); e != nil {
			return e
		}
		ok("Отчёт: " + out)
	}
	return nil
}
