<div align="center">

# LockDoctor

**Repair, not Reinstall.**

Диагностика и обратимое восстановление Deadlock на Windows.

![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-0078D4?logo=windows)
![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)
![Status](https://img.shields.io/badge/status-experimental-orange)

[История версий](CHANGELOG.md) · [Roadmap](ROADMAP.md) · [Релизы](https://github.com/Onmaynec/lock-doc/releases) · [Сообщить об ошибке](https://github.com/Onmaynec/lock-doc/issues/new)

</div>

## Зачем LockDoctor

Deadlock может вылетать из-за устаревших модов, повреждённых VPK и конфликтов ресурсов. LockDoctor помогает локализовать причину, не переустанавливая игру и не удаляя всю сборку модов.

> **Статус:** v0.1.0–v0.6.0 опубликованы; v0.7.0 — разработка и сборка завершены, публикация бинарного релиза отдельно. Все версии экспериментальные; тестирование с реальной игрой на Windows не завершено.

## Возможности v0.7.0

- Поиск Steam и Deadlock, анализ VPK и ошибок нумерации.
- Поиск ресурса по тексту ошибки, проверка CRC32.
- Сравнение ресурсов модов, SHA-256 в глубоком режиме.
- Поэтапный поиск одиночных и групповых причин вылета.
- Анализ локальных журналов и 14 диагностических сценариев.
- Предпросмотр обратимой изоляции, контрольный запуск и откат.
- Импорт текстового отчёта Local Addon Analysis и экспорт JSON.
- Снимки до обновления: Steam buildid, SHA-256 файлов модов, CRC/размер ресурсов базовых VPK в citadel.
- Сравнение снимка с текущим состоянием; подозрительные пересечения без автоматического отключения.

## Быстрый старт

Скачайте ZIP для Windows x64 со страницы Releases, распакуйте его и запустите `LockDoctor.exe` либо `Start.cmd`. Выберите пункт 12 для быстрого ремонта или пункт 1 для общей диагностики. Перед любым изменением закройте Deadlock и менеджер модов; до отката не запускайте менеджер.

```powershell
.\LockDoctor.exe -mode repair
.\LockDoctor.exe -mode repair -interactive
.\LockDoctor.exe -mode audit
.\LockDoctor.exe -mode conflicts -deep -out conflicts.json
.\LockDoctor.exe -mode logs
.\LockDoctor.exe -mode snapshot -out before.json
.\LockDoctor.exe -mode updates -baseline before.json -out after-report.json
```

## Сборка из исходников

Потребуется Go 1.23 или новее:

```powershell
cd src
go test ./...
go vet ./...
go build -trimpath -o ../LockDoctor.exe .
```

## Ограничения и безопасность

Совпадение ресурса не доказывает причину вылета, CRC32 не гарантирует совместимость. Изоляция работает с семействами VPK, не обязательно целыми модами. Некоторые профили могут быть неактивны. Нормализация номеров может активировать ранее не загружавшиеся моды. Дампы не декодируются. Системные и сетевые проблемы пока сопровождаются рекомендациями. Отчёты могут содержать личные пути и строки журналов — проверяйте их перед публикацией. EXE не подписан. Неофициальный проект, не связан с Valve.

