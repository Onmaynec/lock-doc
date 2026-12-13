package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type Collision struct {
	Path  string
	Files []string
}

var colorful bool

func paint(code, s string) string {
	if !colorful {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func rule()            { fmt.Println(paint("36", strings.Repeat("─", 64))) }
func heading(s string) { fmt.Println(); rule(); fmt.Println(paint("1;36", "  "+s)); rule() }
func warn(s string)    { fmt.Println(paint("33", "  ! "+s)) }
func ok(s string)      { fmt.Println(paint("32", "  + "+s)) }
func failure(e error) {
	if e != nil {
		fmt.Println(paint("31", "  × Ошибка: "+e.Error()))
	}
}
func relpath(g, p string) string {
	r, e := filepath.Rel(citadel(g), p)
	if e != nil {
		return p
	}
	return r
}
func menu(g string) {
	heading("L O C K D O C T O R   /   " + version)
	fmt.Println("  Диагностика и восстановление Deadlock")
	fmt.Println("  Игра: " + g)
	if exists(backup(g)) {
		warn("Есть активная или незавершённая сессия. Сначала откат (5).")
	} else {
		ok("Нет активной сессии восстановления")
	}
	fmt.Println("\n  БЫСТРЫЙ СТАРТ")
	fmt.Println(paint("1;32", "  [12] Быстрый ремонт: анализ, рекомендации, контрольный тест"))
	fmt.Println("\n  ДИАГНОСТИКА")
	fmt.Println("  [1] Общая проверка модов и архивов")
	fmt.Println("  [2] Найти ресурс по тексту ошибки / имени файла")
	fmt.Println("  [3] Пошаговый поиск вылета и конфликтующих групп")
	fmt.Println("\n  ВОССТАНОВЛЕНИЕ")
	fmt.Println("  [4] Временно изолировать выбранные VPK")
	fmt.Println("  [5] Откатить изменения LockDoctor")
	fmt.Println("  [6] Временно исправить пропуски нумерации")
	fmt.Println("  [7] Запустить Deadlock через Steam")
	fmt.Println("\n  ДОПОЛНИТЕЛЬНЫЕ ИНСТРУМЕНТЫ")
	fmt.Println("  [8] Проверка целостности VPK (границы / CRC32)")
	fmt.Println("  [9] Сопоставить VPK с отчётом менеджера модов")
	fmt.Println("  [10] Сравнить ресурсы модов: конфликты и дубликаты")
	fmt.Println("  [11] Анализ журналов вылета и поиск подозрительных модов")
	fmt.Println("  [13] База сценариев диагностики")
	fmt.Println("  [14] Сохранить снимок модов до обновления")
	fmt.Println("  [15] Проверить изменения после обновления")
	fmt.Println("  [16] Системная диагностика Windows и Deadlock")
	fmt.Println("  [0] Выход")
	rule()
}
func report(g, target string, r Result) {
	heading("РЕЗУЛЬТАТ ДИАГНОСТИКИ")
	if target != "all" {
		fmt.Println("  Ресурс: " + target)
	}
	fmt.Printf("  Индексы VPK:           %d / %d прочитано\n", r.Scanned, r.Total)
	fmt.Printf("  Архивы с интерфейсом:  %d\n", r.UI)
	fmt.Printf("  Архивы с проблемами:   %d\n", len(r.Broken))
	fmt.Printf("  Ошибки чтения/частей:  %d\n", len(r.Errors))
	fmt.Printf("  Пропуски/структура:    %d\n", len(r.Gaps))
	fmt.Printf("  Пересечения ресурсов: %d (внутри отдельных папок)\n", len(r.Collisions))
	if target != "all" {
		fmt.Printf("  Совпадения запроса:    %d\n", len(r.Hits))
		for i, h := range r.Hits {
			fmt.Printf("  [%d] %s\n", i+1, relpath(g, h.File))
			for j, p := range h.Paths {
				if j == 8 {
					fmt.Println("      …")
					break
				}
				fmt.Println("      " + p)
			}
		}
		if len(r.Hits) == 0 {
			warn("Совпадений нет. Это не доказывает отсутствие неисправного мода.")
		}
	}
	for _, s := range r.Errors {
		warn(s)
	}
	for _, s := range r.Gaps {
		warn(s)
	}
	if len(r.Collisions) > 0 {
		fmt.Println("\n  Примеры пересечений (не обязательно ошибки):")
		for i, c := range r.Collisions {
			if i >= 10 {
				fmt.Printf("  … ещё %d\n", len(r.Collisions)-i)
				break
			}
			fmt.Println("  " + c.Path)
			for _, p := range c.Files {
				fmt.Println("    ↳ " + relpath(g, p))
			}
		}
	}
	fmt.Println("\n  Совпадения и пересечения — признаки для проверки, не доказательство вылета.")
	fmt.Println("  Вложенные профили могут быть неактивны. Содержимое/CRC не проверяются.")
}
func launch(g string) error {
	if exists(backup(g)) && !exists(filepath.Join(backup(g), "active.done")) {
		return errors.New("сначала восстановите незавершённую сессию")
	}
	if runtime.GOOS != "windows" {
		return errors.New("запуск поддерживается только в Windows")
	}
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", "steam://rungameid/1422450").Start()
}
func ensureIdle(g string) error {
	if exists(backup(g)) {
		return errors.New("сначала откатите предыдущую сессию (пункт 5)")
	}
	return closed()
}
func apply(g string, j Journal) error {
	if e := ensureIdle(g); e != nil {
		return e
	}
	if e := stage(g, j); e != nil {
		if exists(backup(g)) {
			if r := restore(g); r != nil {
				return fmt.Errorf("изоляция: %v; откат: %w; не удаляйте резервную папку", e, r)
			}
		}
		return e
	}
	ok("Временная раскладка создана. Оригиналы сохранены.")
	return nil
}
func showPlan(j Journal) {
	fmt.Println("  Папка: " + j.Folder)
	n := 0
	for _, m := range j.Moves {
		if m.Link == "" {
			n++
			fmt.Println("  Отключить: " + m.Original)
		}
	}
	fmt.Printf("  Файлов вне активной раскладки: %d; оригиналов сохранится: %d\n", n, len(j.Moves))
	warn("Остальные архивы получат последовательные номера. Менеджер должен быть закрыт до отката.")
}
func pickHits(g string, r Result) ([]string, error) {
	if len(r.Hits) == 0 {
		return nil, errors.New("нет архивов для выбора")
	}
	for i, h := range r.Hits {
		fmt.Printf("  [%d] %s\n", i+1, relpath(g, h.File))
	}
	s := ask("  Номера через запятую (Enter — отмена): ")
	if s == "" {
		return nil, nil
	}
	var out []string
	seen := map[int]bool{}
	for _, v := range strings.Split(s, ",") {
		n, e := strconv.Atoi(strings.TrimSpace(v))
		if e != nil || n < 1 || n > len(r.Hits) {
			return nil, errors.New("некорректный номер")
		}
		if !seen[n] {
			out = append(out, r.Hits[n-1].File)
			seen[n] = true
		}
	}
	return out, nil
}
func isolate(g string, r Result) error {
	if e := ensureIdle(g); e != nil {
		return e
	}
	p, e := pickHits(g, r)
	if e != nil || len(p) == 0 {
		return e
	}
	d := filepath.Dir(p[0])
	j, e := plan(g, d, p)
	if e != nil {
		m, nums, ge := numbered(d)
		if ge != nil && m != nil && len(nums) > 0 {
			warn("Есть пропуски нумерации. Нормализация может активировать дополнительные моды.")
			if !yes("  Разрешить обратимую нормализацию при изоляции?") {
				return nil
			}
			j, e = planWithGaps(g, d, p, true)
		}
		if e != nil {
			return e
		}
	}
	showPlan(j)
	if !yes("  Применить временную изоляцию?") {
		return nil
	}
	return apply(g, j)
}

// Enumerate folders; scope selection deliberately excludes non-numbered files from tests.
func pickFolder(g string) (string, error) {
	var dirs []string
	c := citadel(g)
	d, e := os.ReadDir(c)
	if e != nil {
		return "", e
	}
	for _, x := range d {
		if !x.IsDir() || !addonName.MatchString(x.Name()) {
			continue
		}
		root := filepath.Join(c, x.Name())
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				_, nums, _ := numbered(p)
				if len(nums) > 0 {
					dirs = append(dirs, p)
				}
			}
			return nil
		})
	}
	sort.Strings(dirs)
	if len(dirs) == 0 {
		return "", errors.New("нет папок с пронумерованными VPK")
	}
	for i, p := range dirs {
		_, n, e := numbered(p)
		s := ""
		if e != nil {
			s = " — " + e.Error()
		}
		fmt.Printf("  [%d] %s (%d архивов)%s\n", i+1, relpath(g, p), len(n), s)
	}
	v := ask("  Папка для теста (Enter — отмена): ")
	if v == "" {
		return "", nil
	}
	n, e := strconv.Atoi(v)
	if e != nil || n < 1 || n > len(dirs) {
		return "", errors.New("некорректный номер папки")
	}
	return dirs[n-1], nil
}
func repairGaps(g string) error {
	if e := ensureIdle(g); e != nil {
		return e
	}
	d, e := pickFolder(g)
	if e != nil || d == "" {
		return e
	}
	_, _, e = numbered(d)
	if e == nil {
		ok("Пропусков нет.")
		return nil
	}
	warn("Изменение нумерации может активировать ранее не загружавшиеся моды. Это обратимый тест, не гарантированное исправление.")
	j, e := planWithGaps(g, d, nil, true)
	if e != nil {
		return e
	}
	showPlan(j)
	if !yes("  Временно восстановить последовательность?") {
		return nil
	}
	return apply(g, j)
}

// Returns 1 = reproduces, 2 = no crash, 0 = abort. Always restore after a completed test.
func trial(g, d string, exclude []string, allowGaps bool, label string) (int, error) {
	heading(label)
	j, e := planWithGaps(g, d, exclude, allowGaps)
	if e != nil {
		return 0, e
	}
	if !yes(fmt.Sprintf("  Временно отключить %d архивов и провести тест?", len(exclude))) {
		return 0, nil
	}
	if e = apply(g, j); e != nil {
		return 0, e
	}
	if yes("  Запустить игру через Steam?") {
		if e = launch(g); e != nil {
			failure(e)
		}
	}
	fmt.Println("  Воспроизведите ту же ошибку, затем полностью закройте игру.")
	var n int
	for {
		s := ask("  [1] Та же ошибка  [2] Ошибки нет  [0] Прервать: ")
		if s == "1" || s == "2" || s == "0" || s == "" {
			n, _ = strconv.Atoi(s)
			break
		}
	}
	if e = closed(); e != nil {
		return 0, fmt.Errorf("%w; сессия сохранена, выполните откат (5)", e)
	}
	if e = restore(g); e != nil {
		return 0, e
	}
	ok("Исходная раскладка восстановлена.")
	return n, nil
}
func complement(all, keep []string) []string {
	m := map[string]bool{}
	for _, p := range keep {
		m[p] = true
	}
	var out []string
	for _, p := range all {
		if !m[p] {
			out = append(out, p)
		}
	}
	return out
}
func guided(g string) error {
	if e := ensureIdle(g); e != nil {
		return e
	}
	heading("ПОИСК ПРИЧИНЫ ВЫЛЕТА")
	fmt.Println("  Тестируются группы VPK из одной папки. Другие папки не меняются.")
	warn("Проверяйте именно одну и ту же ошибку, менеджер не открывайте. Поиск не удаляет моды.")
	d, e := pickFolder(g)
	if e != nil || d == "" {
		return e
	}
	m, nums, e := numbered(d)
	gap := e != nil
	if gap {
		if m == nil || len(nums) == 0 {
			return e
		}
		warn("Есть пропуски. Тесты будут временно нормализовать номера; это может изменить загрузку модов.")
		if !yes("  Согласны на обратимую нормализацию в каждом тесте?") {
			return nil
		}
	}
	var all []string
	for _, n := range nums {
		for _, name := range m[n] {
			if numIndex.MatchString(name) {
				all = append(all, filepath.Join(d, name))
			}
		}
	}
	if len(all) == 0 {
		return errors.New("нет архивов")
	}
	// Establish normalized baseline (if needed) and verify original user-observed crash.
	if gap {
		n, e := trial(g, d, nil, true, "БАЗОВЫЙ ТЕСТ С НОРМАЛИЗАЦИЕЙ")
		if e != nil {
			return e
		}
		if n != 1 {
			warn("В нормализованной раскладке ошибка не подтверждена или тест отменён. Поиск остановлен.")
			return nil
		}
	} else if !yes("  Та же ошибка воспроизводится со всеми текущими модами?") {
		return nil
	}
	n, e := trial(g, d, all, gap, "КОНТРОЛЬНЫЙ ТЕСТ БЕЗ АРХИВОВ ПАПКИ")
	if e != nil {
		return e
	}
	if n != 2 {
		warn("Причина в этой группе не подтверждена. Проверьте другие папки или нестандартные моды.")
		return nil
	}
	tests := 0
	test := func(keep []string) (int, error) {
		tests++
		return trial(g, d, complement(all, keep), gap, fmt.Sprintf("ТЕСТ %d: ВКЛЮЧЕНО %d ИЗ %d", tests, len(keep), len(all)))
	}
	choose := func(group []string) (string, error) {
		heading("МИНИМАЛЬНАЯ ВОСПРОИЗВОДЯЩАЯ ГРУППА")
		if len(group) > 1 {
			warn("Ошибка воспроизводится совместно; отключение отдельного архива не доказывает его неисправность.")
		}
		for i, p := range group {
			fmt.Printf("  [%d] %s\n", i+1, relpath(g, p))
		}
		if len(group) == 1 {
			if yes("  Проверить отключение этого кандидата?") {
				return group[0], nil
			}
			return "", nil
		}
		s := ask("  Какой архив отключить для следующего теста? (Enter — отмена): ")
		if s == "" {
			return "", nil
		}
		i, e := strconv.Atoi(s)
		if e != nil || i < 1 || i > len(group) {
			return "", errors.New("неверный номер")
		}
		return group[i-1], nil
	}
	excluded, verified, e := findRepair(all, test, choose)
	if e != nil {
		return e
	}
	if !verified {
		warn("Поиск отменён; завершённые тесты откачены.")
		return nil
	}
	heading("ПРОВЕРЕННЫЙ НАБОР ОТКЛЮЧЕНИЯ")
	for _, p := range excluded {
		fmt.Println("  " + relpath(g, p))
	}
	ok("По вашим тестам ошибка исчезла при отключении этого набора. Оригиналы возвращены.")
	warn("Набор не обязательно минимален. Это архивы, а не гарантированно отдельные моды.")
	if yes("  Оставить проверенный набор временно отключённым? (откат — пункт 5)") {
		j, e := planWithGaps(g, d, excluded, gap)
		if e != nil {
			return e
		}
		showPlan(j)
		return apply(g, j)
	}

	return nil
}
func run() error {
	game := flag.String("game", "", "путь к папке Deadlock")
	target := flag.String("error", "", "ресурс или текст ошибки")
	mode := flag.String("mode", "menu", "menu, scan, isolate, restore, guided, gaps, audit, conflicts, logs, repair, knowledge, snapshot, updates, system")
	deep := flag.Bool("deep", false, "проверка содержимого (audit/conflicts)")
	out := flag.String("out", "", "новый JSON-файл отчёта или снимка")
	baseline := flag.String("baseline", "", "снимок до обновления (updates)")
	logPath := flag.String("log", "", "путь к текстовому журналу (logs/repair)")
	interactive := flag.Bool("interactive", false, "разрешить интерактивный контрольный тест (repair)")
	launchOptions := flag.String("launch-options", "", "параметры запуска Steam для анализа (system)")
	plain := flag.Bool("plain", false, "без цветового оформления")
	flag.Parse()
	if *plain {
		colorful = false
	}
	if *mode == "knowledge" {
		knowledgeUI()
		return nil
	}
	g, e := selectGame(*game)
	if e != nil {
		return e
	}
	t := targetFrom(*target)
	switch *mode {
	case "system":
		return systemUI(g, *launchOptions, *out)
	case "snapshot":
		return snapshotUI(g, *out)
	case "updates":
		return updatesUI(g, *baseline, *out)
	case "repair":
		return quickRepair(g, *logPath, *out, *interactive)
	case "logs":
		return logsUI(g, *logPath, *out, false)
	case "conflicts":
		return conflictUI(g, *deep, *out)
	case "audit":
		return auditUI(g, *deep, *out)
	case "scan":
		report(g, t, scan(g, t))
		return nil
	case "isolate":
		return isolate(g, scan(g, t))
	case "restore":
		if yes("  Восстановить исходные файлы?") {
			if e = closed(); e != nil {
				return e
			}
			return restore(g)
		}
		return nil
	case "guided":
		return guided(g)
	case "gaps":
		return repairGaps(g)
	case "menu":
	default:
		return errors.New("неизвестный режим")
	}
	for {
		menu(g)
		choice := ask("  Выберите действие › ")
		switch choice {
		case "1":
			heading("СКАНИРОВАНИЕ ВСЕХ МОДОВ")
			report(g, "all", scan(g, "all"))
		case "2":
			v := ask("  Вставьте текст ошибки, путь или имя ресурса (Enter — отмена): ")
			if v != "" {
				t = targetFrom(v)
				if t == strings.ToLower(v) && strings.Contains(t, " ") && !strings.Contains(t, "/") {
					warn("Не удалось извлечь путь ресурса. Для неизвестной ошибки используйте пункт 3.")
				}
				report(g, t, scan(g, t))
			}
		case "3":
			failure(guided(g))
		case "4":
			v := ask("  Ресурс или имя (Enter — список всех архивов): ")
			failure(isolate(g, scan(g, targetFrom(v))))
		case "5":
			if !exists(backup(g)) {
				ok("Нет активной сессии.")
			} else if yes("  Восстановить исходную раскладку?") {
				if e = closed(); e == nil {
					e = restore(g)
				}
				if e == nil {
					ok("Исходные файлы восстановлены.")
				} else {
					failure(e)
				}
			}
		case "6":
			failure(repairGaps(g))
		case "7":
			failure(launch(g))
		case "8":
			deep := yes("  Проверять CRC32 всех ресурсов? (нет — быстрая проверка границ)")
			out := strings.Trim(ask("  Путь нового JSON-отчёта (Enter — без сохранения): "), `"`)
			failure(auditUI(g, deep, out))
		case "9":
			path := ask("  Путь к сохранённому тексту Local Addon Analysis: ")
			if path != "" {
				d, e := pickFolder(g)
				if e != nil {
					failure(e)
				} else if d != "" {
					failure(modLookup(g, path, d))
				}
			}
		case "10":
			deep := yes("  Проверить реальное содержимое пересечений SHA-256? (нет — CRC/размер из индекса)")
			out := strings.Trim(ask("  Путь нового JSON-отчёта (Enter — без сохранения): "), `"`)
			failure(conflictUI(g, deep, out))
		case "11":
			failure(logsUI(g, "", "", true))
		case "12":
			failure(quickRepair(g, "", "", true))
		case "13":
			knowledgeUI()
		case "14":
			p := strings.Trim(ask("  Новый файл снимка (Enter — отмена): "), `"`)
			if p != "" {
				failure(snapshotUI(g, p))
			}
		case "15":
			p := strings.Trim(ask("  Файл снимка до обновления (Enter — отмена): "), `"`)
			if p != "" {
				out := strings.Trim(ask("  Новый JSON отчёта (Enter — без сохранения): "), `"`)
				failure(updatesUI(g, p, out))
			}
		case "16":
			v := ask("  Параметры запуска Steam (Enter — пропустить): ")
			out := strings.Trim(ask("  Новый JSON-отчёт (Enter — без сохранения): "), `"`)
			failure(systemUI(g, v, out))
		case "0", "":
			return nil
		default:
			warn("Неизвестный пункт меню.")
		}
		if choice != "7" {
			ask("\n  Enter — вернуться в меню…")
		}
	}
}
