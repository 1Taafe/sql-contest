#!/usr/bin/env bash
# Обновляет репозиторий и пересобирает/перезапускает приложение в Docker.
#
# Запуск из папки с репозиторием:
#   ./deploy.sh
#
# Если скрипт лежит вне репозитория, путь можно задать явно:
#   REPO_DIR=/path/to/sql-contest ./deploy.sh

set -Eeuo pipefail

REPO_DIR="${REPO_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)}"
cd "$REPO_DIR"

echo "==> Папка репозитория: $REPO_DIR"

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "Ошибка: $REPO_DIR не является git-репозиторием." >&2
  exit 1
fi

if ! git diff --quiet || ! git diff --cached --quiet; then
  echo "Ошибка: в репозитории есть незакоммиченные изменения. Сначала уберите или закоммитьте их." >&2
  git status --short >&2
  exit 1
fi

if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
  COMPOSE=(docker compose)
elif command -v docker-compose >/dev/null 2>&1; then
  COMPOSE=(docker-compose)
else
  echo "Ошибка: не найден Docker Compose (нужен «docker compose» или «docker-compose»)." >&2
  exit 1
fi

echo "==> Получение обновлений из git"
GIT_TERMINAL_PROMPT="${GIT_TERMINAL_PROMPT:-0}" git pull --ff-only

if [ ! -f .env ]; then
  echo "==> Файл .env не найден, создаю из .env.example"
  cp .env.example .env
  echo "    Внимание: проверьте пароли и настройки в .env перед использованием в продакшене." >&2
fi

mkdir -p "$REPO_DIR/.deploy"
started_at=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
build_start=$(date +%s)
echo "==> Сборка приложения"
"${COMPOSE[@]}" build
build_end=$(date +%s)
up_start=$(date +%s)
echo "==> Запуск приложения"
"${COMPOSE[@]}" up -d --remove-orphans
up_end=$(date +%s)
completed_at=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
commit=$(git rev-parse --short HEAD)
cat > "$REPO_DIR/.deploy/metrics.json" <<EOF
{"deployedAt":"$completed_at","startedAt":"$started_at","buildSeconds":$((build_end - build_start)),"deploySeconds":$((up_end - up_start)),"commit":"$commit"}
EOF

echo "==> Состояние контейнеров"
"${COMPOSE[@]}" ps

echo "==> Готово"
