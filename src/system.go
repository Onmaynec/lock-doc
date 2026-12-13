package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const gib = uint64(1 << 30)

type GPUInfo struct {
	Name          string
	DriverVersion string
}
type HostInfo struct {
	OS              string
	Build           string
	CPU             string
	LogicalCPUs     int
	MemoryTotal     uint64
	MemoryFree      uint64
	PagefileKnown   bool
	PagefileMiB     uint64
	GPUs            []GPUInfo
	Errors          []string
}
type DiskInfo struct {
	Known bool
	Free  uint64
	Total uint64
}
type SystemCheck struct {
	ID, Level, Message, Advice string
}
type SystemReport struct {
	Version        string
	Created        time.Time
	SteamBuild     string
	Host           HostInfo
	Disk           DiskInfo
	LaunchProvided bool
	LaunchFlags    []string
	Checks         []SystemCheck
}

// Launch options are user-provided. Only known flag names are recorded;
// never read Steam account data or retain arbitrary arguments.
func recognizedLaunchFlags(raw string) []string {
	known := map[string]bool{"-dx11": true, "-vulkan": true, "-dx12": true, "-autoconfig": true, "-safe": true, "-insecure": true, "-condebug": true, "-windowed": true, "-fullscreen": true}
	var result []string
	seen := map[string]bool{}
	for _, token := range strings.Fields(raw) {
		key := strings.ToLower(strings.Trim(token, `"'`))
		if known[key] && !seen[key] {
			result = append(result, key)
			seen[key] = true
		}
	}
	return result
}

func evaluateSystem(h HostInfo, d DiskInfo, flags []string, launchProvided bool) []SystemCheck {
	var checks []SystemCheck
	add := func(id, level, msg, advice string) {
		checks = append(checks, SystemCheck{id, level, msg, advice})
	}
	if h.MemoryTotal == 0 || h.MemoryFree > h.MemoryTotal {
		add("memory", "unknown", "Объём RAM недоступен или противоречив.", "Проверьте память в диспетчере задач.")
	} else if h.MemoryFree < 2*gib {
		add("memory", "warning", "На момент проверки свободно менее 2 ГиБ RAM.", "Закройте ненужные приложения и повторите тест. Это эвристика, не системные требования игры.")
	} else {
		add("memory", "info", "Критически низкий остаток RAM по эвристике не выявлен.", "")
	}
	if !h.PagefileKnown {
		add("pagefile", "unknown", "Сведения о файле подкачки недоступны.", "")
	} else if h.PagefileMiB == 0 {
		add("pagefile", "warning", "Активный файл подкачки не обнаружен.", "Проверьте настройки виртуальной памяти Windows; предпочтительно управление системой.")
	}
	if !d.Known {
		add("disk", "unknown", "Свободное место на томе игры не удалось определить.", "Проверьте диск в Проводнике.")
	} else if d.Free < 5*gib {
		add("disk", "warning", "На томе игры доступно менее 5 ГиБ.", "Освободите место перед обновлением Steam. Размер необходимого обновления может быть значительно больше.")
	} else {
		add("disk", "info", "Остаток места не ниже диагностического порога 5 ГиБ.", "")
	}
	if len(h.GPUs) == 0 {
		add("gpu", "unknown", "Список видеоадаптеров недоступен.", "Проверьте диспетчер устройств.")
	}
	for _, gpu := range h.GPUs {
		if strings.Contains(strings.ToLower(gpu.Name), "basic display") {
			add("gpu-basic", "warning", "Обнаружен Microsoft Basic Display Adapter.", "Если используется для игры, проверьте установку драйвера производителя GPU.")
		}
		if gpu.DriverVersion == "" {
			add("gpu-driver", "unknown", "Версия одного из видеодрайверов недоступна.", "")
		}
	}
	if !launchProvided {
		add("launch", "unknown", "Параметры запуска Steam не предоставлены.", "Для проверки скопируйте их из свойств Deadlock.")
	} else {
		set := map[string]bool{}
		for _, f := range flags {
			set[f] = true
		}
		n := 0
		for _, f := range []string{"-dx11", "-dx12", "-vulkan"} {
			if set[f] {
				n++
			}
		}
		if n > 1 {
			add("launch-renderer", "warning", "Указано несколько параметров выбора графического API.", "Сохраните исходные параметры и протестируйте запуск без конфликтующего набора. Поддержка конкретных ключей зависит от игры.")
		}
		if set["-windowed"] && set["-fullscreen"] {
			add("launch-window", "warning", "Одновременно указаны оконный и полноэкранный режимы.", "Проверьте запуск без одного из параметров.")
		}
		if set["-autoconfig"] || set["-safe"] {
			add("launch-config", "info", "Указан параметр диагностического запуска или сброса настроек.", "Проверьте его назначение; не оставляйте временные параметры без необходимости.")
		}
		if set["-insecure"] {
			add("launch-insecure", "warning", "Указан -insecure.", "Не используйте отключение защитных механизмов для исправления вылетов; проверьте исходные параметры Steam.")
		}
	}
	return checks
}

func inspectGameConfig(g string) []SystemCheck {
	var checks []SystemCheck
	add := func(id, level, msg, advice string) {
		checks = append(checks, SystemCheck{id, level, msg, advice})
	}
	c := citadel(g)
	if gameBuild(g) == "" {
		add("steam-build", "unknown", "Steam buildid не прочитан.", "Проверьте установку через Steam; это не доказывает повреждение игры.")
	}
	if exists(backup(g)) {
		add("recovery", "warning", "Есть активная сессия восстановления LockDoctor.", "Перед обновлением игры выполните откат через пункт 5.")
	}
	entries, err := os.ReadDir(c)
	if err != nil {
		add("base-vpk", "unknown", "Каталог citadel не прочитан.", "Проверьте доступ к файлам игры.")
	} else {
		count := 0
		for _, e := range entries {
			if strings.HasSuffix(strings.ToLower(e.Name()), "_dir.vpk") && regular(filepath.Join(c, e.Name())) {
				count++
			}
		}
		if count == 0 {
			add("base-vpk", "warning", "В citadel нет обычных базовых *_dir.vpk.", "Проверьте расположение архивов и состояние загрузки Steam; не удаляйте моды.")
		} else {
			add("base-vpk", "info", fmt.Sprintf("Базовых индексных VPK в citadel: %d. Содержимое не проверялось.", count), "")
		}
	}
	cfg := filepath.Join(c, "cfg")
	resolved, err := filepath.EvalSymlinks(cfg)
	if err == nil && inside(c, resolved) && strings.EqualFold(filepath.Clean(cfg), filepath.Clean(resolved)) {
		files, err := os.ReadDir(cfg)
		if err == nil {
			count := 0
			for _, f := range files {
				if strings.EqualFold(filepath.Ext(f.Name()), ".cfg") && regular(filepath.Join(cfg, f.Name())) {
					count++
				}
			}
			add("cfg", "info", fmt.Sprintf("Обычных .cfg в игровом каталоге: %d. Содержимое не читается.", count), "")
		} else {
			add("cfg", "unknown", "Каталог cfg недоступен.", "")
		}
	} else {
		add("cfg", "unknown", "Каталог cfg отсутствует, недоступен или является ссылкой.", "")
	}
	return checks
}

func collectSystemReport(g, launch string) SystemReport {
	h, d := probeHost(g)
	flags := recognizedLaunchFlags(launch)
	r := SystemReport{Version: version, Created: time.Now().UTC(), SteamBuild: gameBuild(g), Host: h, Disk: d, LaunchProvided: strings.TrimSpace(launch) != "", LaunchFlags: flags}
	r.Checks = append(evaluateSystem(h, d, flags, r.LaunchProvided), inspectGameConfig(g)...)
	return r
}

func systemUI(g, launch, out string) error {
	heading("СИСТЕМНАЯ ДИАГНОСТИКА / ТОЛЬКО ЧТЕНИЕ")
	fmt.Println("  Проверка Windows, памяти, видеоадаптеров и диска; запрос может занять до 30 секунд.")
	r := collectSystemReport(g, launch)
	fmt.Printf("  ОС: %s (%s) | Steam build: %s\n", safeEvidence(r.Host.OS), safeEvidence(r.Host.Build), r.SteamBuild)
	fmt.Printf("  CPU: %s | логических потоков: %d\n", safeEvidence(r.Host.CPU), r.Host.LogicalCPUs)
	if r.Host.MemoryTotal > 0 {
		fmt.Printf("  RAM: %.1f / %.1f ГиБ свободно\n", float64(r.Host.MemoryFree)/float64(gib), float64(r.Host.MemoryTotal)/float64(gib))
	}
	if r.Host.PagefileKnown {
		fmt.Printf("  Активный файл подкачки: %d МиБ\n", r.Host.PagefileMiB)
	}
	for _, gpu := range r.Host.GPUs {
		fmt.Printf("  GPU: %s | драйвер: %s\n", safeEvidence(gpu.Name), safeEvidence(gpu.DriverVersion))
	}
	if r.Disk.Known {
		fmt.Printf("  Том игры: %.1f / %.1f ГиБ доступно\n", float64(r.Disk.Free)/float64(gib), float64(r.Disk.Total)/float64(gib))
	}
	for _, msg := range r.Host.Errors {
		warn(safeEvidence(msg))
	}
	for _, c := range r.Checks {
		switch c.Level {
		case "warning", "unknown":
			warn(c.Message)
		default:
			fmt.Println("  · " + c.Message)
		}
		if c.Advice != "" {
			fmt.Println("    " + c.Advice)
		}
	}
	fmt.Println("  Пороговые значения эвристические. Причина вылета не подтверждена.")
	fmt.Println("  Файлы игры, реестр, драйверы и параметры Steam не изменены.")
	if out != "" {
		if err := saveJSON(out, r); err != nil {
			return err
		}
		ok("Отчёт сохранён.")
	}
	return nil
}

func unsupportedHost() HostInfo {
	return HostInfo{OS: runtime.GOOS, LogicalCPUs: runtime.NumCPU(), Errors: []string{"Системный опрос CIM поддерживается только в Windows."}}
}
