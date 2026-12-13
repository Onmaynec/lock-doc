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

> **Статус:** актуальные опубликованные сборки доступны в Releases. Версии 0.x экспериментальные; тестирование с реальной игрой на Windows не завершено.

## Возможности v0.9.0

- Поиск Steam и Deadlock, анализ VPK и ошибок нумерации.
- Поиск ресурса по тексту ошибки, проверка CRC32.
- Сравнение ресурсов модов, SHA-256 в глубоком режиме.
- Поэтапный поиск одиночных и групповых причин вылета.
- Анализ локальных журналов и 14 диагностических сценариев.
- Предпросмотр обратимой изоляции, контрольный запуск и откат.
- Импорт текстового отчёта Local Addon Analysis и экспорт JSON.
- Снимки до обновления: Steam buildid, SHA-256 файлов модов, CRC/размер ресурсов базовых VPK в citadel.
- Сравнение снимка с текущим состоянием; подозрительные пересечения без автоматического отключения.

- Системная диагностика Windows: RAM, CPU, GPU и версия драйвера, файл подкачки, свободное место, признаки проблем конфигурации и введённые параметры запуска Steam. Только чтение.

- Интерактивное меню Windows: пять разделов, стрелки, подсказки, статус восстановления, цифровой резервный режим.

## Быстрый старт

Скачайте ZIP для Windows x64 со страницы Releases, распакуйте его и запустите `LockDoctor.exe` либо `Start.cmd`. Выберите «Быстрый ремонт» или «Общая проверка модов». Стрелки вверх/вниз выбирают действие, влево/вправо — раздел, Enter открывает его, F2 переключает на цифровое меню, Esc завершает работу. В узком или неподдерживаемом терминале используется цифровое меню. Перед любым изменением закройте Deadlock и менеджер модов; до отката не запускайте менеджер.

```powershell
.\LockDoctor.exe -mode tui
.\LockDoctor.exe -mode text
.\LockDoctor.exe -mode repair
.\LockDoctor.exe -mode repair -interactive
.\LockDoctor.exe -mode audit
.\LockDoctor.exe -mode conflicts -deep -out conflicts.json
.\LockDoctor.exe -mode logs
.\LockDoctor.exe -mode system -out system-report.json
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

## CI/CD и выпуск версий

[![CI and Release](https://github.com/Onmaynec/lock-doc/actions/workflows/ci-release.yml/badge.svg)](https://github.com/Onmaynec/lock-doc/actions/workflows/ci-release.yml)

Разработка ведётся в отдельных ветках через Pull Request в main. CI запускает go test, go vet и сборку Windows x64 на Windows и Linux. После слияния в main (или ручного запуска workflow на main) публикация происходит только после успешных проверок, если версия в VERSION и src/main.go совпадает и ещё не имеет релиза или тега. Существующие релизы и теги не перезаписываются.

Для новой версии обновите VERSION, константу version, CHANGELOG и документацию в одном PR. GitHub Actions собирает ZIP с EXE, исходниками, инструкциями и SHA-256; контрольная сумма ZIP публикуется отдельным вложением. Версии 0.x публикуются как pre-release. Сборка CI может отличаться побайтно от ранее распространённой локальной сборки; её происхождение указывается в BUILD.txt внутри ZIP. Права записи нужны только заданию публикации на main. PR из форков не публикуют релизы.

## Ограничения и безопасность

Совпадение ресурса не доказывает причину вылета, CRC32 не гарантирует совместимость. Изоляция работает с семействами VPK, не обязательно целыми модами. Некоторые профили могут быть неактивны. Нормализация номеров может активировать ранее не загружавшиеся моды. Дампы не декодируются. Системные проверки используют локальный Windows CIM/PowerShell и эвристические пороги, не проверяют актуальность драйверов онлайн и не изменяют настройки. Сетевые проблемы сопровождаются рекомендациями. Отчёты могут содержать личные пути и строки журналов — проверяйте их перед публикацией. EXE не подписан. Неофициальный проект, не связан с Valve.

