package main

import (
	"fmt"
	"strings"
)

// Single catalog for the text menu and interactive menu. IDs are stable CLI
// action identifiers, not positions. Selecting an action does not bypass its
// existing confirmation or recovery checks.
type MenuAction struct {
	ID, Title, Hint string
}
type MenuSection struct {
	Title   string
	Actions []MenuAction
}
var menuSections = []MenuSection{
	{"Быстрый старт", []MenuAction{
		{"12", "Быстрый ремонт", "Общая проверка и контрольный запуск; изменения только с подтверждением."},
		{"1", "Общая проверка модов", "Индексы VPK, части архивов, нумерация и пересечения."},
		{"11", "Анализ журналов вылета", "Свежие журналы, критические ошибки и подозрительные ресурсы."},
		{"16", "Системная диагностика", "Windows, память, диск, драйверы и параметры запуска."},
	}},
	{"Диагностика модов", []MenuAction{
		{"2", "Найти ресурс по тексту ошибки", "Поиск имени ресурса внутри VPK."},
		{"3", "Поиск мода, вызывающего вылет", "Проверка групп модов с контрольными запусками."},
		{"8", "Проверка целостности VPK", "Границы данных и дополнительная проверка CRC32."},
		{"9", "Сопоставить архивы с модами", "Импорт текстового отчёта Local Addon Analysis."},
		{"10", "Конфликты и дубликаты", "Сравнение ресурсов по CRC32 или SHA-256."},
	}},
	{"Восстановление", []MenuAction{
		{"4", "Временно изолировать архивы", "Сохраняет оригиналы; требует подтверждения."},
		{"5", "Откатить изменения", "Возвращает исходную раскладку VPK."},
		{"17", "Проверить сессию восстановления", "Проверка журнала, конфликтов и SHA-256 без изменения архивов."},
		{"6", "Временно исправить нумерацию", "Может активировать другие моды; обратимый тест."},
		{"7", "Запустить Deadlock через Steam", "Запуск игры для контрольной проверки."},
	}},
	{"Совместимость", []MenuAction{
		{"14", "Снимок до обновления", "Сохранить контрольные суммы и индекс ресурсов."},
		{"15", "Сравнение после обновления", "Найти изменившиеся файлы и возможные конфликты."},
	}},
	{"Справка", []MenuAction{
		{"13", "База сценариев диагностики", "Локальные рекомендации по известным типам ошибок."},
		{"0", "Выход", "Закрыть LockDoctor; активная сессия сохраняется."},
	}},
}

type menuCursor struct {
	Section, Row int
}
type menuKey int
const (
	keyNone menuKey = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyHome
	keyEnd
	keyEnter
	keyEscape
	keyText
)
func (c menuCursor) valid() bool {
	return c.Section >= 0 && c.Section < len(menuSections) &&
		c.Row >= 0 && c.Row < len(menuSections[c.Section].Actions)
}
func (c menuCursor) action() MenuAction {
	if !c.valid() {
		c = menuCursor{}
	}
	return menuSections[c.Section].Actions[c.Row]
}
func (c menuCursor) move(key menuKey) menuCursor {
	if !c.valid() {
		c = menuCursor{}
	}
	n := len(menuSections[c.Section].Actions)
	switch key {
	case keyUp:
		c.Row = (c.Row+n-1)%n
	case keyDown:
		c.Row = (c.Row+1)%n
	case keyLeft:
		c.Section = (c.Section+len(menuSections)-1)%len(menuSections)
		c.Row = 0
	case keyRight:
		c.Section = (c.Section+1)%len(menuSections)
		c.Row = 0
	case keyHome:
		c.Row = 0
	case keyEnd:
		c.Row = n-1
	}
	return c
}

func menuActionByID(id string) (MenuAction, bool) {
	for _, section := range menuSections {
		for _, action := range section.Actions {
			if action.ID == id {
				return action, true
			}
		}
	}
	return MenuAction{}, false
}

// Bound screen lines, discard control characters in dynamic labels. Width is
// approximate for unusual wide Unicode characters; static UI is Cyrillic/ASCII.
func fitMenuLine(s string, width int) string {
	s = safeEvidence(s)
	if width <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return string(r[:width-1]) + "…"
}
func renderDashboard(g string, active bool, c menuCursor, width int) string {
	if !c.valid() {
		c = menuCursor{}
	}
	if width < 1 {
		width = 1
	}
	if width > 100 {
		width = 100
	}
	var b strings.Builder
	line := func(s string) {
		b.WriteString("  "+fitMenuLine(s, width-4)+"\n")
	}
	colorLine := func(code, s string) {
		b.WriteString("  "+paint(code, fitMenuLine(s, width-4))+"\n")
	}
	colorLine("1;36", "LOCKDOCTOR  /  "+version+"  /  Repair, not Reinstall")
	line("Игра: "+g)
	if active {
		colorLine("1;33", "! Сессия восстановления активна — откат: раздел 3, пункт 5")
	} else {
		colorLine("32", "+ Нет активной сессии восстановления")
	}
	line(strings.Repeat("─", max(0,width-4)))
	colorLine("1;36", fmt.Sprintf("РАЗДЕЛ %d/%d · %s", c.Section+1,len(menuSections),menuSections[c.Section].Title))
	for i, a := range menuSections[c.Section].Actions {
		label := fmt.Sprintf("[%s] %s", a.ID, a.Title)
		if i == c.Row {
			colorLine("1;36;7", "> "+label)
		} else {
			line("  "+label)
		}
	}
	// Keep the description and key legend in a consistent position.
	for i := len(menuSections[c.Section].Actions); i < 5; i++ {
		line("")
	}
	line(strings.Repeat("─", max(0,width-4)))
	line("Подсказка: "+c.action().Hint)
	line("")
	line("↑/↓ Выбор   ←/→ Раздел   Enter Открыть")
	line("Home/End Начало/конец   F2 Цифровое меню   Esc Выход")
	return b.String()
}

func renderTextMenu(g string) {
	heading("L O C K D O C T O R   /   "+version)
	fmt.Println("  Диагностика и восстановление Deadlock")
	fmt.Println("  Игра: "+safeEvidence(g))
	if exists(backup(g)) {
		warn("Есть активная или незавершённая сессия. Сначала откат (5).")
	} else {
		ok("Нет активной сессии восстановления")
	}
	for _, s := range menuSections {
		fmt.Println("\n  "+strings.ToUpper(s.Title))
		for _, a := range s.Actions {
			fmt.Printf("  [%s] %s\n", a.ID,a.Title)
		}
	}
	rule()
}
