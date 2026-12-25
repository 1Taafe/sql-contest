# Сторонние компоненты и лицензии

Проект распространяется под лицензией Apache License 2.0 (см. `LICENSE`).
Ниже перечислены основные сторонние библиотеки. Полные тексты лицензий и
уведомления об авторских правах входят в состав соответствующих пакетов
(`frontend/node_modules`, `frontend/package-lock.json`, `backend/go.sum`) и
должны сохраняться при распространении исходников или собранных бинарников.

## Бэкенд (Go)

| Компонент | Лицензия |
|---|---|
| `github.com/go-pdf/fpdf` | MIT |
| `github.com/jackc/pgx/v5` | MIT |
| `github.com/jackc/pgpassfile` | MIT |
| `github.com/jackc/pgservicefile` | MIT |
| `github.com/jackc/puddle/v2` | MIT |
| `github.com/sijms/go-ora/v2` | MIT |
| `golang.org/x/crypto` | BSD-3-Clause |
| `golang.org/x/image` | BSD-3-Clause |
| `golang.org/x/sync` | BSD-3-Clause |
| `golang.org/x/text` | BSD-3-Clause |
| Go runtime / standard library | BSD-3-Clause |

## Фронтенд (npm)

Основные runtime-зависимости:

| Компонент | Лицензия |
|---|---|
| `react`, `react-dom` | MIT |
| `@mui/material`, `@mui/icons-material` | MIT |
| `@emotion/react`, `@emotion/styled` | MIT |
| `@tanstack/react-query` | MIT |
| `@codemirror/lang-sql`, CodeMirror packages | MIT |
| `@uiw/react-codemirror` | MIT |
| `i18next`, `react-i18next` | MIT |
| `react-router-dom` | MIT |
| `mermaid` | MIT |

Сводка по `frontend/package-lock.json` (включая транзитивные и build-time
пакеты): MIT, ISC, BSD-3-Clause, Apache-2.0 и CC-BY-4.0. Copyleft-лицензий
(GPL, AGPL, LGPL, MPL, SSPL) среди зависимостей нет.

Отдельно:
- `typescript`, `baseline-browser-mapping` — Apache-2.0 (инструменты сборки).
- `caniuse-lite` — CC-BY-4.0 (данные для сборки; требуется атрибуция при
  распространении этих данных).
- `hoist-non-react-statics`, `react-transition-group`, `source-map` —
  BSD-3-Clause (сохраняйте уведомления об авторских правах).

## Среда выполнения

- PostgreSQL распространяется под PostgreSQL License.
- Oracle Database Free (`gvenzl/oracle-free`) регулируется условиями Oracle
  Free Use Terms and Conditions и не является open-source компонентом.
- Базовый Docker-образ Alpine содержит пакеты с собственными лицензиями
  (включая GPL-2.0); при публикации готового образа учитывайте их условия.

## Логотип

Векторный логотип БГТУ/факультета в `frontend/src/components/LogoBackdrop.tsx`
принадлежит университету. Для публичного распространения за пределами
университета требуется разрешение правообладателя либо замена логотипа.
