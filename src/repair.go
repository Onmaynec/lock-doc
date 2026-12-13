package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

type RepairRule struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Steps    []string `json:"steps"`
}

// Local, curated troubleshooting recipes. These are diagnostic hypotheses, not
// a database of verified game bugs or a reason to automatically modify files.
var repairRules = []RepairRule{
	{"LD-001", "Ошибка интерфейса Panorama", "panorama", []string{"Найдите архивы с указанным ресурсом (пункт 2).", "Проверьте запуск с временно отключённым кандидатом; при отсутствии совпадений используйте пункт 3."}},
	{"LD-002", "Ошибка архива или контрольной суммы", "archive", []string{"Запустите проверку границ и CRC32 (пункт 8).", "Изолируйте только подтверждённый архив мода; основной архив игры не изменяйте."}},
	{"LD-003", "Ошибка видеоустройства или графики", "graphics", []string{"Проверьте драйвер видеокарты и недавно изменённые параметры запуска.", "Сравните запуск без сторонних оверлеев и нестандартных параметров; меняйте по одному параметру."}},
	{"LD-004", "Недостаток памяти", "memory", []string{"Проверьте RAM, VRAM, свободное место и настройки файла подкачки.", "Закройте ненужные приложения и повторите запуск; не отключайте файл подкачки."}},
	{"LD-005", "Сетевая ошибка", "network", []string{"Проверьте подключение и состояние Steam/игровых серверов.", "Повторите подключение; не сбрасывайте сеть и не отключайте брандмауэр автоматически."}},
	{"LD-006", "Ошибка доступа или записи", "permissions", []string{"Проверьте свободное место, права доступа и блокировки указанного файла.", "Закройте игру и менеджер модов; не отключайте антивирус целиком."}},
	{"LD-007", "Ошибка конфигурации", "configuration", []string{"Проверьте параметры запуска и указанный конфигурационный файл.", "Перед ручным изменением сохраните копию конфигурации."}},
	{"LD-008", "Отсутствующий или несовместимый ресурс", "resource", []string{"Найдите точный путь ресурса в архивах (пункт 2).", "Проверьте кандидата контрольным запуском или выполните поиск группами (пункт 3)."}},
	{"LD-009", "Аварийное завершение процесса", "native_crash", []string{"Сохраните свежий журнал и дамп, если они есть.", "Проверьте воспроизводимость без модов; код исключения не определяет причину сам по себе."}},
	{"LD-010", "Не читается индекс VPK или отсутствуют части", "broken_vpk", []string{"Проверьте архив глубокой проверкой (пункт 8).", "Если ошибка воспроизводится, временно отключите соответствующее семейство VPK."}},
	{"LD-011", "Пропуски или нестандартная нумерация", "numbering", []string{"Проверьте папку и порядок загрузки; пропуск сам по себе не доказывает вылет.", "Пункт 6 — отдельный обратимый тест нормализации. Он может активировать ранее не загружавшиеся моды."}},
	{"LD-012", "Пересечения ресурсов модов", "collision", []string{"Пункт 10 — сравните содержимое пересекающихся ресурсов.", "Разные данные — потенциальный конфликт, а не доказательство; используйте контрольные запуски."}},
	{"LD-013", "Недостаточно данных для определения причины", "unknown", []string{"Воспроизведите ошибку и сохраните свежий журнал (пункт 11).", "Если без модов ошибка исчезает, используйте поиск по группам (пункт 3)."}},
	{"LD-014", "Незавершённая сессия восстановления", "recovery", []string{"Закройте игру и менеджер модов. Выполните откат (пункт 5).", "Не удаляйте резервную папку и не запускайте менеджер до завершения отката."}},
}

type RepairCandidate struct {
	Archive     string   `json:"archive"`
	Evidence    []string `json:"evidence"`
	Scope       string   `json:"scope"`
	Testable    bool     `json:"testable"`
	Restriction string   `json:"restriction,omitempty"`
}
type RepairPlan struct {
	Version        string            `json:"version"`
	Created        time.Time         `json:"created"`
	Game           string            `json:"game"`
	ActiveRecovery bool              `json:"active_recovery"`
	Total          int               `json:"archives_total"`
	Readable       int               `json:"archives_readable"`
	Broken         int               `json:"broken_archives"`
	Collisions     int               `json:"resource_overlaps"`
	Gaps           []string          `json:"numbering_warnings,omitempty"`
	Errors         []string          `json:"scan_errors,omitempty"`
	Log            *CrashReport      `json:"log,omitempty"`
	Notes          []string          `json:"notes"`
	Rules          []RepairRule      `json:"rules"`
	Candidates     []RepairCandidate `json:"candidates"`
}

func candidatePlan(g, rel string, gaps bool) (Journal, error) {
	if filepath.IsAbs(rel) || filepath.Clean(rel) != rel || rel == "." {
		return Journal{}, errors.New("некорректный путь кандидата")
	}
	p := filepath.Join(citadel(g), rel)
	if !inside(citadel(g), p) || !regular(p) || !numIndex.MatchString(filepath.Base(p)) {
		return Journal{}, errors.New("архив не поддерживает автоматическую изоляцию")
	}
	return planWithGaps(g, filepath.Dir(p), []string{p}, gaps)
}
func buildRepairPlan(g, logPath string) RepairPlan {
	p := RepairPlan{Version: version, Created: time.Now(), Game: g, ActiveRecovery: exists(backup(g))}
	cats := map[string]bool{}
	add := func(cat string) {
		if cats[cat] {
			return
		}
		for _, r := range repairRules {
			if r.Category == cat {
				p.Rules = append(p.Rules, r)
				cats[cat] = true
				return
			}
		}
	}
	if p.ActiveRecovery {
		add("recovery")
		p.Notes = append(p.Notes, "Диагностика временной раскладки пропущена до отката.")
		return p
	}
	r := scan(g, "all")
	p.Total, p.Readable, p.Broken, p.Collisions = r.Total, r.Scanned, len(r.Broken), len(r.Collisions)
	p.Gaps, p.Errors = r.Gaps, r.Errors
	evidence := map[string][]string{}
	for _, h := range r.Broken {
		rel := relpath(g, h.File)
		evidence[rel] = append(evidence[rel], "Индекс не читается или отсутствует часть VPK; причина вылета не подтверждена.")
	}
	if len(r.Broken) > 0 {
		add("broken_vpk")
	}
	if len(r.Gaps) > 0 {
		add("numbering")
	}
	if len(r.Collisions) > 0 {
		add("collision")
	}
	if len(r.Errors) > 0 {
		p.Notes = append(p.Notes, "Есть ошибки чтения или обхода; результат может быть неполным.")
	}
	if logPath == "" {
		files, issues := discoverLogs(g)
		p.Notes = append(p.Notes, issues...)
		for _, f := range files {
			if f.Kind == "log" {
				logPath = f.Path
				break
			}
		}
	}
	if logPath != "" {
		log, e := analyzeLog(g, logPath, true)
		if e != nil {
			p.Notes = append(p.Notes, "Журнал недоступен: "+e.Error())
		} else {
			p.Log = &log
			if log.AgeWarning {
				p.Notes = append(p.Notes, "Журнал старше 24 часов; сначала воспроизведите текущую ошибку.")
			}
			for _, f := range log.Findings {
				add(f.Category)
			}
			// Old logs and routine errors can be read, but never promoted to test candidates.
			if !log.AgeWarning {
				fatalTargets := map[string]bool{}
				for _, f := range log.Findings {
					if f.Severity == "fatal" && (f.Category == "panorama" || f.Category == "archive" || f.Category == "resource") {
						for _, t := range f.Resources {
							fatalTargets[t] = true
						}
					}
				}
				for _, c := range log.Candidates {
					for _, t := range c.Resources {
						if fatalTargets[t] {
							evidence[c.Archive] = append(evidence[c.Archive], "Совпадение ресурса из критической строки: "+t)
						}
					}
				}
			}
		}
	} else {
		p.Notes = append(p.Notes, "Текстовый журнал не найден; можно включить -condebug в параметрах запуска Steam.")
	}
	if len(evidence) == 0 {
		add("unknown")
	}
	for rel, why := range evidence {
		scope := "вложенный профиль; активность неизвестна"
		if addonName.MatchString(filepath.Dir(rel)) {
			scope = "корневая папка модов; активность не проверена"
		}
		c := RepairCandidate{Archive: rel, Evidence: why, Scope: scope}
		if _, e := candidatePlan(g, rel, false); e == nil {
			c.Testable = true
		} else {
			c.Restriction = e.Error()
		}
		p.Candidates = append(p.Candidates, c)
	}
	sort.Slice(p.Candidates, func(i, j int) bool { return p.Candidates[i].Archive < p.Candidates[j].Archive })
	p.Notes = append(p.Notes, "Совпадения и дефекты архивов не доказывают причину вылета. Порядок загрузки и активность профилей не определены.")
	return p
}
func showRepair(p RepairPlan) {
	heading("БЫСТРЫЙ РЕМОНТ / ПРЕДВАРИТЕЛЬНЫЙ АНАЛИЗ")
	fmt.Printf("  VPK: %d/%d прочитано | проблемных: %d | пересечений: %d\n", p.Readable, p.Total, p.Broken, p.Collisions)
	if p.Log != nil {
		fmt.Printf("  Журнал: %s | %s\n", safeEvidence(p.Log.Source.Path), p.Log.Source.Modified.Local().Format("2006-01-02 15:04"))
	}
	for _, s := range p.Notes {
		warn(safeEvidence(s))
	}
	for _, s := range p.Gaps {
		warn(safeEvidence(s))
	}
	for _, r := range p.Rules {
		fmt.Printf("\n  %s · %s\n", r.ID, r.Title)
		for _, s := range r.Steps {
			fmt.Println("    - " + s)
		}
	}
	fmt.Println("\n  КАНДИДАТЫ ДЛЯ КОНТРОЛЬНОГО ЗАПУСКА")
	for i, c := range p.Candidates {
		fmt.Printf("  [%d] %s — %s\n", i+1, safeEvidence(c.Archive), c.Scope)
		for _, s := range c.Evidence {
			fmt.Println("      " + safeEvidence(s))
		}
		if !c.Testable {
			warn("Изоляция в быстром режиме недоступна: " + safeEvidence(c.Restriction))
		}
	}
	if len(p.Candidates) == 0 {
		fmt.Println("  Нет кандидатов по текущим данным.")
	}
	ok("Анализ завершён. Файлы игры не изменены.")
}
func quickRepair(g, logPath, out string, interactive bool) error {
	p := buildRepairPlan(g, logPath)
	showRepair(p)
	if out != "" {
		if e := saveJSON(out, p); e != nil {
			return e
		}
		ok("Отчёт сохранён: " + out)
	}
	if !interactive || p.ActiveRecovery {
		return nil
	}
	if len(p.Candidates) == 0 {
		if yes("  Перейти к пошаговому поиску по группам?") {
			return guided(g)
		}
		return nil
	}
	s := ask("  Номер кандидата для теста (г — поиск группами, Enter — выход): ")
	if strings.EqualFold(s, "г") {
		return guided(g)
	}
	if s == "" {
		return nil
	}
	i, e := strconv.Atoi(s)
	if e != nil || i < 1 || i > len(p.Candidates) {
		return errors.New("неверный номер")
	}
	c := p.Candidates[i-1]
	if !c.Testable {
		return errors.New("быстрый тест недоступен; используйте соответствующий отдельный инструмент")
	}
	if e = ensureIdle(g); e != nil {
		return e
	}
	j, e := candidatePlan(g, c.Archive, false)
	if e != nil {
		return e
	}
	heading("ПРЕДПРОСМОТР ИЗОЛЯЦИИ")
	showPlan(j)
	for _, m := range j.Moves {
		if m.Link != "" && m.Link != m.Original {
			fmt.Printf("    %s -> %s\n", m.Original, m.Link)
		}
	}
	warn("Отключается семейство VPK, не обязательно весь мод. Менеджер должен оставаться закрытым. Откат — пункт 5.")
	if !yes("  Та же ошибка воспроизводится сейчас, выбранная папка активна, выполнить временный тест?") {
		return nil
	}
	latest, e := candidatePlan(g, c.Archive, false)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(j, latest) {
		return errors.New("раскладка изменилась после предпросмотра; повторите анализ")
	}
	if e = apply(g, j); e != nil {
		return e
	}
	if yes("  Запустить Deadlock через Steam?") {
		if e = launch(g); e != nil {
			failure(e)
		}
	}
	fmt.Println("  Проверьте именно исходную ошибку и полностью закройте игру.")
	result := ask("  [1] Ошибка осталась  [2] Ошибка исчезла  [0] Не уверен / отмена: ")
	if e = closed(); e != nil {
		return fmt.Errorf("%w; сессия сохранена, откат — пункт 5", e)
	}
	if result == "2" && yes("  Оставить проверенное отключение до ручного отката?") {
		ok("По вашему тесту ошибка исчезла; оригиналы сохранены, откат — пункт 5.")
		return nil
	}
	if e = restore(g); e != nil {
		return e
	}
	ok("Исходная раскладка восстановлена.")
	if result == "1" {
		warn("Кандидат не устранил ошибку сам по себе; попробуйте поиск группами (3).")
	}
	return nil
}
func knowledgeUI() {
	heading("БАЗА СЦЕНАРИЕВ ДИАГНОСТИКИ")
	fmt.Println("  Локальные рекомендации, не подтверждённая база багов Deadlock.")
	for _, r := range repairRules {
		fmt.Printf("\n  %s · %s\n", r.ID, r.Title)
		for _, s := range r.Steps {
			fmt.Println("    - " + s)
		}
	}
}
