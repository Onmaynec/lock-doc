package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

const logLimit int64 = 4 * 1024 * 1024
const maxFindings = 40
const maxTargets = 12

type LogFile struct {
	Path     string    `json:"path"`
	Modified time.Time `json:"modified"`
	Size     int64     `json:"size"`
	Kind     string    `json:"kind"`
}
type LogFinding struct {
	Category       string   `json:"category"`
	Severity       string   `json:"severity"`
	Line           int      `json:"line_in_sample"`
	Evidence       string   `json:"evidence"`
	Resources      []string `json:"resources,omitempty"`
	Recommendation string   `json:"recommendation"`
}
type LogCandidate struct {
	Archive   string   `json:"archive"`
	Resources []string `json:"resources"`
}
type CrashReport struct {
	Version        string         `json:"version"`
	Created        time.Time      `json:"created"`
	Source         LogFile        `json:"source"`
	TailOnly       bool           `json:"tail_only"`
	BytesRead      int64          `json:"bytes_read"`
	AgeWarning     bool           `json:"older_than_24h"`
	Findings       []LogFinding   `json:"findings"`
	Omitted        int            `json:"omitted_findings"`
	Targets        []string       `json:"targets"`
	TargetsOmitted int            `json:"omitted_targets"`
	Candidates     []LogCandidate `json:"candidates"`
	IndexesRead    int            `json:"indexes_read"`
	ScanErrors     []string       `json:"scan_errors,omitempty"`
}

// Scan only local game log locations, not entire drives or Steam account data.
func discoverLogs(g string) ([]LogFile, []string) {
	var found []LogFile
	var issues []string
	seen := map[string]bool{}
	add := func(p string, info fs.FileInfo) {
		if !info.Mode().IsRegular() {
			return
		}
		name := strings.ToLower(info.Name())
		ext := strings.ToLower(filepath.Ext(name))
		kind := ""
		switch ext {
		case ".log":
			kind = "log"
		case ".txt":
			if strings.Contains(name, "crash") || name == "console.txt" || strings.HasPrefix(name, "error") {
				kind = "log"
			}
		case ".dmp", ".mdmp":
			kind = "dump"
		}
		if kind == "" {
			return
		}
		key := strings.ToLower(filepath.Clean(p))
		if seen[key] {
			return
		}
		seen[key] = true
		found = append(found, LogFile{p, info.ModTime(), info.Size(), kind})
	}
	// Only known locations. Do not traverse assets, mods, or arbitrary junctions.
	roots := []string{g, filepath.Join(g, "game"), citadel(g), filepath.Join(g, "game", "bin", "win64")}
	for _, base := range roots {
		for _, suffix := range []string{"", "logs", "crash", "crashes", "dumps", "crashdumps"} {
			dir := filepath.Join(base, suffix)
			resolved, e := filepath.EvalSymlinks(dir)
			if e != nil {
				if !os.IsNotExist(e) {
					issues = append(issues, dir+": "+e.Error())
				}
				continue
			}
			if !inside(g, resolved) {
				issues = append(issues, dir+": путь вне игры пропущен")
				continue
			}
			if !strings.EqualFold(filepath.Clean(dir), filepath.Clean(resolved)) {
				issues = append(issues, dir+": ссылка пропущена")
				continue
			}
			entries, e := os.ReadDir(dir)
			if e != nil {
				issues = append(issues, dir+": "+e.Error())
				continue
			}
			for _, d := range entries {
				if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
					continue
				}
				info, e := d.Info()
				if e != nil {
					issues = append(issues, filepath.Join(dir, d.Name())+": "+e.Error())
					continue
				}
				add(filepath.Join(dir, d.Name()), info)
			}
		}
	}
	// WER local dumps, only files explicitly named for Deadlock. No recursive traversal.
	if app := os.Getenv("LOCALAPPDATA"); app != "" {
		dir := filepath.Join(app, "CrashDumps")
		if entries, e := os.ReadDir(dir); e == nil {
			for _, d := range entries {
				name := strings.ToLower(d.Name())
				if !strings.HasPrefix(name, "deadlock.exe.") || !strings.HasSuffix(name, ".dmp") || d.Type()&os.ModeSymlink != 0 {
					continue
				}
				if info, e := d.Info(); e == nil {
					add(filepath.Join(dir, d.Name()), info)
				}
			}
		} else if !os.IsNotExist(e) {
			issues = append(issues, dir+": "+e.Error())
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].Modified.Equal(found[j].Modified) {
			return found[i].Path < found[j].Path
		}
		return found[i].Modified.After(found[j].Modified)
	})
	return found, issues
}

// Bounded tail read; supports UTF-8 and BOM-marked UTF-16. Partial first line discarded.
func readLogTail(p string) (string, LogFile, bool, int64, error) {
	var lf LogFile
	if !regular(p) {
		return "", lf, false, 0, errors.New("журнал не является обычным файлом")
	}
	f, e := os.Open(p)
	if e != nil {
		return "", lf, false, 0, e
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil {
		return "", lf, false, 0, e
	}
	if !s.Mode().IsRegular() {
		return "", lf, false, 0, errors.New("не обычный файл")
	}
	lf = LogFile{p, s.ModTime(), s.Size(), "log"}
	var bom [2]byte
	n, _ := f.ReadAt(bom[:], 0)
	wide := n == 2 && ((bom[0] == 0xff && bom[1] == 0xfe) || (bom[0] == 0xfe && bom[1] == 0xff))
	start := int64(0)
	if s.Size() > logLimit {
		start = s.Size() - logLimit
		if wide && start%2 != 0 {
			start++
		}
	}
	if _, e = f.Seek(start, io.SeekStart); e != nil {
		return "", lf, false, 0, e
	}
	b, e := io.ReadAll(io.LimitReader(f, logLimit))
	if e != nil {
		return "", lf, false, 0, e
	}
	size := int64(len(b))
	var text string
	if wide {
		var u []uint16
		for i := 0; i+1 < len(b); i += 2 {
			if bom[0] == 0xff {
				u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
			} else {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			}
		}
		text = string(utf16.Decode(u))
	} else {
		if strings.IndexByte(string(b), 0) >= 0 {
			return "", lf, start > 0, size, errors.New("двоичные данные: нужен текстовый журнал, а не дамп")
		}
		text = strings.ToValidUTF8(string(b), "�")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	if start > 0 {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			text = ""
		}
	}
	return text, lf, start > 0, size, nil
}

var logPathPattern = regexp.MustCompile(`(?i)(?:panorama|materials|models|particles|sounds|soundevents|scripts|resource|maps|fonts|shaders)[\\/][a-z0-9_\\/ .-]+?\.(?:v[a-z0-9_]+|xml|js|css|png|wav|txt|json|webm|mp3|ogg)(?:_c)?\b`)
var errorMarker = regexp.MustCompile(`(?i)\b(?:error|failed|failure|fatal|exception|missing|corrupt(?:ed|ion)?|invalid|unable|cannot|can't|could not|not found|crash(?:ed)?|timeout|timed out|denied|mismatch|ошибка|сбой)\b`)
var benignMarker = regexp.MustCompile(`(?i)\b(?:no errors?|0 errors?|without errors?|no failures?|0 failures?|error count\s*[:=]\s*0|no crash|no fatal errors?)\b`)
var crashReporterMarker = regexp.MustCompile(`(?i)\bcrash (?:reporter|handler|reporting|dump collection)\b`)
var memoryMarker = regexp.MustCompile(`(?i)out of (?:video )?memory|not enough memory|0xc0000017`)
var fatalMarker = regexp.MustCompile(`(?i)\bfatal(?: error)?\b|\bcrashed\b|unhandled exception|access violation|0xc0000005|0xc000001d|0x887a000[567]|dxgi_error_device_(?:removed|hung|reset)|vk_error_device_lost`)
var logRules = []struct {
	cat, advice string
	re          *regexp.Regexp
}{
	{"panorama", "Пункт 2 — поиск точного ресурса; затем пункт 3 — контрольный поиск по группам модов.", regexp.MustCompile(`(?i)unable to find child|panorama|\.vxml(?:_c)?\b|\.vjs(?:_c)?\b|\.vcss(?:_c)?\b`)},
	{"graphics", "Проверьте версию драйвера GPU и нестандартные параметры запуска/оверлеи. Не удаляйте моды только по этому сообщению.", regexp.MustCompile(`(?i)dxgi_error|device (?:removed|hung|lost|reset)|vk_error|d3d(?:11|12)|direct3d|vulkan|0x887a000[567]|shader`)},
	{"archive", "Пункт 8 — проверка VPK (CRC32 и части архивов). Повреждение основного архива игры требует отдельной проверки.", regexp.MustCompile(`(?i)\.vpk\b|\bcrc(?:32)?\b|checksum|archive|pak[0-9]+_`)},
	{"memory", "Проверьте свободную RAM, файл подкачки и VRAM. Если ошибка повторяется, сохраните свежий лог и дамп.", regexp.MustCompile(`(?i)out of memory|out of video memory|failed to allocate|allocation failed|not enough memory|0xc0000017`)},
	{"network", "Проверьте соединение и доступность Steam/серверов. Сетевые сообщения не доказывают неисправность мода.", regexp.MustCompile(`(?i)connection|network|handshake|steamnetworking|matchmaking|disconnect|timed out|timeout`)},
	{"permissions", "Проверьте доступ к указанному файлу, свободное место и историю блокировок антивируса. Не отключайте защиту целиком.", regexp.MustCompile(`(?i)access (?:is )?denied|permission denied|sharing violation|disk full|no space left|read.only`)},
	{"configuration", "Проверьте указанный конфиг и параметры запуска. Не удаляйте настройки без резервной копии.", regexp.MustCompile(`(?i)\b(?:cfg|config)[/\\]|video\.txt|gameinfo\.gi|launch option`)},
	{"resource", "Пункт 2 — поиск ресурса; пункт 3 — проверка модов контрольным запуском.", regexp.MustCompile(`(?i)resource|\.vmdl(?:_c)?\b|\.vtex(?:_c)?\b|\.vmat(?:_c)?\b|\.vpcf(?:_c)?\b|\.vsnd(?:_c)?\b`)},
	{"native_crash", "Сохраните свежий журнал и дамп. Проверьте воспроизводимость без модов; код исключения сам по себе не определяет причину.", regexp.MustCompile(`(?i)access violation|unhandled exception|0xc0000005|0xc000001d|client\.dll|engine2\.dll|deadlock\.exe`)},
}

func safeEvidence(s string) string {
	// Avoid terminal escape injection and extremely long lines; keep evidence local.
	s = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > 700 {
		return string(r[:700]) + "…"
	}
	return string(r)
}
func classifyLogLine(line string, n int) (LogFinding, bool) {
	f := LogFinding{Line: n, Severity: "warning", Category: "other", Recommendation: "Воспроизведите ту же ошибку и проверьте свежий журнал; при связи с модами используйте пункт 3."}
	signal := benignMarker.ReplaceAllString(line, "")
	signal = crashReporterMarker.ReplaceAllString(signal, "")
	// Suppress common summary/command lines; actual fatal or error lines still accepted.
	if !errorMarker.MatchString(signal) && !fatalMarker.MatchString(signal) && !strings.Contains(strings.ToLower(signal), "[error]") && !memoryMarker.MatchString(signal) && !strings.Contains(strings.ToLower(signal), "disk full") {
		return f, false
	}
	if fatalMarker.MatchString(signal) {
		f.Severity = "fatal"
	} else {
		f.Severity = "error"
	}
	for _, rule := range logRules {
		if rule.re.MatchString(line) {
			f.Category = rule.cat
			f.Recommendation = rule.advice
			break
		}
	}
	seen := map[string]bool{}
	for _, p := range logPathPattern.FindAllString(line, 8) {
		t := targetFrom(p)
		if !seen[t] {
			f.Resources = append(f.Resources, t)
			seen[t] = true
		}
	}
	f.Evidence = safeEvidence(line)
	return f, true
}
func parseLog(text string) ([]LogFinding, int) {
	// Newest findings retained; fatal signals take precedence over ordinary errors.
	var findings []LogFinding
	total := 0
	rd := bufio.NewReader(strings.NewReader(text))
	for i := 1; ; i++ {
		line, e := rd.ReadString('\n')
		if len(line) > 0 {
			if f, ok := classifyLogLine(line, i); ok {
				total++
				findings = append(findings, f)
				if len(findings) > maxFindings {
					drop := 0
					for j, v := range findings {
						if v.Severity != "fatal" {
							drop = j
							break
						}
					}
					findings = append(findings[:drop], findings[drop+1:]...)
				}
			}
		}
		if e != nil {
			break
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.Severity != b.Severity {
			return a.Severity == "fatal"
		}
		return a.Line > b.Line
	})
	return findings, total - len(findings)
}
func collectTargets(fs []LogFinding) ([]string, int) {
	var targets []string
	seen := map[string]bool{}
	omitted := 0
	for _, f := range fs {
		for _, t := range f.Resources {
			if seen[t] {
				continue
			}
			seen[t] = true
			if len(targets) < maxTargets {
				targets = append(targets, t)
			} else {
				omitted++
			}
		}
	}
	return targets, omitted
}

// One pass over mod indexes, exact resource paths; no collision map or archive payload reads.
func correlateLogs(g string, targets []string) ([]LogCandidate, int, []string) {
	if len(targets) == 0 {
		return nil, 0, nil
	}
	var candidates []LogCandidate
	var issues []string
	read := 0
	base := citadel(g)
	dirs, e := os.ReadDir(base)
	if e != nil {
		return nil, 0, []string{e.Error()}
	}
	for _, d := range dirs {
		if !d.IsDir() || !addonName.MatchString(d.Name()) {
			continue
		}
		root := filepath.Join(base, d.Name())
		e = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				issues = append(issues, p+": "+err.Error())
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".vpk") || shardFile.MatchString(d.Name()) {
				return nil
			}
			if !regular(p) {
				issues = append(issues, p+": нестандартный файл")
				return nil
			}
			entries, e := readVPK(p)
			if e != nil {
				issues = append(issues, p+": "+e.Error())
				return nil
			}
			read++
			seen := map[string]bool{}
			for _, en := range entries {
				for _, target := range targets {
					if matches(en.Path, target) {
						seen[target] = true
					}
				}
			}
			if len(seen) > 0 {
				c := LogCandidate{Archive: relpath(g, p)}
				for _, t := range targets {
					if seen[t] {
						c.Resources = append(c.Resources, t)
					}
				}
				candidates = append(candidates, c)
			}
			return nil
		})
		if e != nil {
			issues = append(issues, e.Error())
		}
	}
	return candidates, read, issues
}
func analyzeLog(g, p string, correlate bool) (CrashReport, error) {
	r := CrashReport{Version: version, Created: time.Now()}
	if ext := strings.ToLower(filepath.Ext(p)); ext == ".dmp" || ext == ".mdmp" {
		return r, errors.New("дамп не является текстовым журналом; требуется отдельный анализатор дампов")
	}
	text, source, tail, n, e := readLogTail(p)
	if e != nil {
		return r, e
	}
	r.Source = source
	r.TailOnly = tail
	r.BytesRead = n
	r.AgeWarning = time.Since(source.Modified) > 24*time.Hour
	r.Findings, r.Omitted = parseLog(text)
	r.Targets, r.TargetsOmitted = collectTargets(r.Findings)
	if correlate {
		r.Candidates, r.IndexesRead, r.ScanErrors = correlateLogs(g, r.Targets)
	}
	return r, nil
}
func categoryLabel(s string) string {
	switch s {
	case "panorama":
		return "Интерфейс Panorama"
	case "graphics":
		return "Графика / GPU"
	case "archive":
		return "VPK / архивы"
	case "memory":
		return "Память"
	case "network":
		return "Сеть / Steam"
	case "permissions":
		return "Доступ / диск"
	case "configuration":
		return "Конфигурация"
	case "resource":
		return "Игровые ресурсы"
	case "native_crash":
		return "Сбой процесса"
	default:
		return "Неклассифицированная ошибка"
	}
}
func logReport(r CrashReport) {
	heading("АНАЛИЗ ЖУРНАЛА")
	fmt.Printf("  Файл: %s\n  Изменён: %s\n  Прочитано: %d байт\n", safeEvidence(r.Source.Path), r.Source.Modified.Local().Format("2006-01-02 15:04:05"), r.BytesRead)
	if r.TailOnly {
		warn("Прочитан только конец журнала (до 4 МБ); номера строк относительны этому фрагменту.")
	}
	if r.AgeWarning {
		warn("Журнал старше 24 часов. Он может относиться к другому запуску.")
	}
	if len(r.Findings) == 0 {
		warn("Характерных сообщений не найдено. Это не исключает вылет или проблему модов.")
	}
	for i, f := range r.Findings {
		if i >= 12 {
			fmt.Printf("  … ещё %d (полный список в JSON)\n", len(r.Findings)-i)
			break
		}
		label := "ОШИБКА"
		color := "33"
		if f.Severity == "fatal" {
			label = "КРИТИЧЕСКИЙ ПРИЗНАК"
			color = "31"
		}
		fmt.Printf("\n  %s · %s · строка %d\n", paint(color, label), categoryLabel(f.Category), f.Line)
		fmt.Println("    " + f.Evidence)
		fmt.Println("    → " + f.Recommendation)
	}
	if r.Omitted > 0 {
		fmt.Printf("  Дополнительные сообщения вне лимита: %d\n", r.Omitted)
	}
	if len(r.Targets) > 0 {
		fmt.Printf("\n  Извлечено путей ресурсов: %d; индексов прочитано: %d\n", len(r.Targets), r.IndexesRead)
		for _, t := range r.Targets {
			fmt.Println("    " + t)
		}
		if r.TargetsOmitted > 0 {
			warn(fmt.Sprintf("Дополнительные пути вне лимита: %d", r.TargetsOmitted))
		}
		for i, c := range r.Candidates {
			if i >= 20 {
				fmt.Printf("  … ещё %d (полный список в JSON)\n", len(r.Candidates)-i)
				break
			}
			fmt.Printf("  Кандидат: %s\n    %s\n", safeEvidence(c.Archive), strings.Join(c.Resources, ", "))
		}
		if len(r.Candidates) == 0 {
			warn("Совпадающих модов в прочитанных индексах нет.")
		}
	}
	for i, s := range r.ScanErrors {
		if i >= 10 {
			fmt.Printf("  … ещё %d ошибок чтения\n", len(r.ScanErrors)-i)
			break
		}
		warn(safeEvidence(s))
	}
	fmt.Println("\n  Это эвристическая диагностика, а не доказательство причины. Профили могут быть неактивны.")
	fmt.Println("  Для подтверждения используйте контрольный запуск (пункт 3). Ничего не изменено.")
}
func loggingHint() {
	fmt.Println("  В Steam: Deadlock → Свойства → Общие → Параметры запуска.")
	fmt.Println("  Добавьте -condebug к имеющимся параметрам, воспроизведите ошибку, закройте игру.")
	fmt.Println("  Проверьте game\\citadel\\console.log. После диагностики флаг можно убрать.")
}
func logsUI(g, path, out string, interactive bool) error {
	if path == "" {
		heading("ПОИСК ЖУРНАЛОВ И ДАМПОВ")
		files, issues := discoverLogs(g)
		for _, s := range issues {
			warn(safeEvidence(s))
		}
		var logs []LogFile
		dumps := 0
		for _, f := range files {
			if f.Kind == "dump" {
				dumps++
				if dumps <= 8 {
					fmt.Printf("  Дамп: %s (%s)\n", safeEvidence(f.Path), f.Modified.Local().Format("2006-01-02 15:04"))
				}
			} else {
				logs = append(logs, f)
			}
		}
		if dumps > 0 {
			fmt.Printf("  Дампов: %d. Они только перечислены; содержимое не анализируется.\n", dumps)
		}
		if len(logs) == 0 {
			warn("Текстовые журналы не обнаружены в известных папках.")
			loggingHint()
			if !interactive {
				return nil
			}
			path = strings.Trim(ask("  Путь к другому журналу (Enter — выход): "), `"`)
			if path == "" {
				return nil
			}
		} else {
			for i, f := range logs {
				if i >= 30 {
					break
				}
				fmt.Printf("  [%d] %s | %s | %d байт\n", i+1, safeEvidence(f.Path), f.Modified.Local().Format("2006-01-02 15:04"), f.Size)
			}
			if len(logs) > 30 {
				fmt.Println("  Показаны 30 самых свежих журналов.")
			}
			path = logs[0].Path
			if interactive {
				v := ask("  Номер журнала (Enter — самый свежий, 0 — выход): ")
				if v == "0" {
					return nil
				}
				if v != "" {
					n, e := strconv.Atoi(v)
					if e != nil || n < 1 || n > len(logs) || n > 30 {
						return errors.New("неверный номер журнала")
					}
					path = logs[n-1].Path
				}
			}
		}
	}
	r, e := analyzeLog(g, path, true)
	if e != nil {
		return e
	}
	logReport(r)
	if interactive && out == "" {
		fmt.Println("  Внимание: JSON включает фрагменты журнала и локальные пути. Проверьте их перед передачей.")
		out = strings.Trim(ask("  Путь нового JSON-отчёта (Enter — без сохранения): "), `"`)
	}
	if out != "" {
		if e = saveJSON(out, r); e != nil {
			return e
		}
		ok("Отчёт сохранён: " + out)
	}
	return nil
}
