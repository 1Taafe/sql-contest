# Ручные шаги после аудита безопасности

Код обновлён и запушен в `main` (коммиты `781d631` и `8c1740c`). На сервере осталось
выкатить его и вручную применить настройки `.env`, Google OAuth и nginx.

---

## 0. Выкатить обновление на сервер

- [ ] На сервере перейти в папку репозитория и запустить деплой:

  ```bash
  cd /путь/к/sql-contest
  ./deploy.sh
  ```

  Скрипт сделает `git pull --ff-only`, пересоберёт образ и перезапустит контейнеры.

- [ ] Проверить, что контейнер приложения поднялся:

  ```bash
  docker compose ps
  docker compose logs --tail=50 app
  ```

---

## 1. Обновить Google Cloud Console (сделать ДО смены `PUBLIC_URL`)

Сейчас в production `PUBLIC_URL` содержит `:443`, поэтому Google получает
`redirect_uri=https://contest.belstu.space:443/api/auth/google/callback`.

- [ ] Открыть Google Cloud Console → **APIs & Services → Credentials**.
- [ ] Выбрать OAuth 2.0 Client ID (Web application).
- [ ] В **Authorized redirect URIs** добавить новый адрес без порта:

  ```text
  https://contest.belstu.space/api/auth/google/callback
  ```

  Старый вариант с `:443` пока не удалять — он нужен до переключения `.env`.

- [ ] В **Authorized JavaScript origins** проверить наличие:

  ```text
  https://contest.belstu.space
  ```

- [ ] Сохранить изменения и подождать несколько минут.

---

## 2. Настроить `.env` на сервере

- [ ] Сделать резервную копию:

  ```bash
  cp .env .env.bak.$(date +%F-%H%M)
  ```

- [ ] Проверить/выставить значения:

  ```env
  PUBLIC_URL=https://contest.belstu.space
  COOKIE_SECURE=true
  TRUST_PROXY=true
  REGISTRATION_MODE=invite
  REGISTRATION_EMAIL_DOMAINS=
  EMAIL_VERIFICATION=false
  PROCTOR_DATA_DIR=/app/data/proctoring
  PROCTOR_RETENTION_DAYS=3
  ```

  Пояснения:

  - `PUBLIC_URL` — без `:443`, иначе редиректы OAuth и страницы ошибок уходят на адрес с портом.
  - `COOKIE_SECURE=true` — cookie сессии и OAuth передаются только по HTTPS.
  - `TRUST_PROXY=true` — приложение берёт реальный IP клиента из заголовков nginx (нужно для лимитов входа).
  - `REGISTRATION_MODE=invite` — самостоятельная регистрация закрыта, новые аккаунты создаются по приглашениям.
    Допустимые значения: `invite`, `domain`, `open`; неизвестное значение трактуется как `invite`.
  - `REGISTRATION_EMAIL_DOMAINS` — используется только в режиме `domain`; в режиме `invite` пустое значение нормально.
  - `EMAIL_VERIFICATION=false` — не включать, пока не настроена реальная отправка писем (сейчас письма только пишутся в лог).
  - `PROCTOR_DATA_DIR` и `PROCTOR_RETENTION_DAYS` — папка для снимков экрана прокторинга внутри контейнера и срок
    их хранения после окончания работы (по умолчанию 3 дня). В Docker снимки лежат в именованном volume
    `proctor_data`; не заменяйте его на bind-mount без прав для пользователя контейнера (`uid 10001`).
    Значения из `.env` применятся при пересоздании контейнера.

- [ ] Пересоздать контейнер приложения, чтобы он подхватил `.env` (простого `restart` недостаточно):

  ```bash
  docker compose up -d --force-recreate app
  ```

- [ ] Проверить ответ приложения:

  ```bash
  curl -sS https://contest.belstu.space/api/auth/me
  ```

  Должно быть `"registrationMode":"invite"`.

---

## 3. Почистить конфигурацию nginx

Сейчас на production nginx всё ещё:

- отдаёт `Server: nginx/1.24.0 (Ubuntu)`;
- дублирует `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`;
- отдаёт второй `Strict-Transport-Security: max-age=31536000` без `includeSubDomains`.

- [ ] Найти текущий конфиг и проблемные строки:

  ```bash
  sudo nginx -T 2>/dev/null | grep -nE 'add_header[[:space:]]+(Strict-Transport-Security|X-Content-Type-Options|X-Frame-Options|Referrer-Policy)|server_tokens'
  ls -l /etc/nginx/sites-enabled/
  ```

- [ ] Сделать резервную копию файла конфигурации, например:

  ```bash
  sudo cp /etc/nginx/sites-available/contest.belstu.space \
    /etc/nginx/sites-available/contest.belstu.space.bak.$(date +%F)
  ```

- [ ] Удалить из `server`/`location` собственные директивы заголовков безопасности — их теперь отдаёт приложение:

  ```nginx
  add_header Strict-Transport-Security "max-age=31536000" always;
  add_header X-Content-Type-Options nosniff always;
  add_header X-Frame-Options SAMEORIGIN always;
  add_header Referrer-Policy strict-origin-when-cross-origin always;
  ```

- [ ] В `/etc/nginx/nginx.conf` внутри блока `http { ... }` добавить:

  ```nginx
  server_tokens off;
  ```

- [ ] Убедиться, что в `location /` передаются заголовки прокси:

  ```nginx
  proxy_set_header Host $host;
  proxy_set_header X-Real-IP $remote_addr;
  proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
  proxy_set_header X-Forwarded-Proto $scheme;
  ```

  `X-Real-IP` обязателен: приложение использует его для ограничений входа.

- [ ] Проверить, что нет строки, скрывающей HSTS от приложения:

  ```nginx
  proxy_hide_header Strict-Transport-Security;
  ```

  Если есть — удалить.

- [ ] Проверить размер тела запроса — он нужен для загрузки схем и снимков прокторинга:

  ```nginx
  client_max_body_size 25m;
  ```

- [ ] Убедиться, что nginx не переопределяет и не скрывает `Permissions-Policy` приложения: для прокторинга
  в нём должно быть `display-capture=(self)` (см. `curl -sSI https://contest.belstu.space/` ниже).
  Демонстрация экрана (`getDisplayMedia`) в браузерах работает только по HTTPS.

- [ ] Проверить конфигурацию и перезагрузить nginx:

  ```bash
  sudo nginx -t
  sudo systemctl reload nginx
  ```

Готовый пример конфигурации для nginx 1.24: `deploy/nginx.conf.example`.
В нём используется совместимый синтаксис `listen 443 ssl http2;` (не `http2 on;`).

---

## 4. Проверить результат

### Заголовки

```bash
curl -sSI https://contest.belstu.space/ | grep -iE '^(server|strict-transport-security|x-content-type-options|x-frame-options|referrer-policy|content-security-policy|permissions-policy):'
```

Ожидается:

- `server: nginx` — без версии и без `(Ubuntu)`;
- `strict-transport-security` — ровно одна строка с `includeSubDomains`;
- `x-content-type-options`, `x-frame-options`, `referrer-policy` — по одной строке;
- `content-security-policy` и `permissions-policy` — присутствуют.

### Google OAuth

- [ ] Проверить `redirect_uri` без `:443`:

  ```bash
  curl -sS -D - -o /dev/null https://contest.belstu.space/api/auth/google/start | grep -i '^location:'
  ```

  В адресе должно быть:

  ```text
  redirect_uri=https%3A%2F%2Fcontest.belstu.space%2Fapi%2Fauth%2Fgoogle%2Fcallback
  ```

- [ ] Проверить ошибку callback и атрибуты удаляемой cookie:

  ```bash
  curl -sS -D - -o /dev/null 'https://contest.belstu.space/api/auth/google/callback?state=x' \
    | grep -iE '^(location:|set-cookie:)'
  ```

  Должно быть:

  - `location: https://contest.belstu.space/login?googleError=google_state` — без `:443`;
  - в `set-cookie` для `oauth_state=`: `HttpOnly`, `Secure`, `SameSite=Lax`.

- [ ] Проверить реальный вход через Google в браузере.

- [ ] После успешной проверки удалить старый redirect URI с `:443` из Google Cloud Console.

### Регистрация и лимиты

- [ ] Проверить, что самостоятельная регистрация закрыта:

  ```bash
  curl -sS -i -H 'Content-Type: application/json' \
    --data '{"email":"probe@example.invalid","password":"password1","lastName":"A","firstName":"B","course":1,"group":"G"}' \
    https://contest.belstu.space/api/auth/register
  ```

  Ожидается `403 {"error":"registration_closed"}`.

- [ ] Проверить, что порт backend не открыт снаружи мимо nginx:

  ```bash
  curl -sS -o /dev/null -w '%{http_code}\n' --max-time 5 http://contest.belstu.space:8080/ || true
  sudo ss -ltnp | grep 8080
  ```

  Снаружи порт `8080` должен быть недоступен. Если он слушает `0.0.0.0`, закройте его firewall’ом
  или привяжите в `docker-compose.yml` к localhost:

  ```yaml
  ports:
    - "127.0.0.1:${APP_PORT:-8080}:8080"
  ```

  Это важно при `TRUST_PROXY=true`, чтобы нельзя было обойти лимиты по IP прямым запросом на backend.

---

## 5. Опционально / требует решения

- [ ] Публичная турнирная таблица `/api/contests/{id}/leaderboard` доступна без входа и отдаёт ФИО,
  курс, группу и результаты участников. Если это не задумано как публичный рейтинг — нужно ограничить
  доступ авторизацией или скрыть персональные данные для анонимных пользователей (изменение кода).

---

## 6. Если что-то пошло не так

- Откатить nginx:

  ```bash
  sudo cp /etc/nginx/sites-available/contest.belstu.space.bak.ГОД-МЕСЯЦ-ДЕНЬ \
    /etc/nginx/sites-available/contest.belstu.space
  sudo nginx -t && sudo systemctl reload nginx
  ```

- Откатить `.env`:

  ```bash
  cp .env.bak.ГОД-МЕСЯЦ-ЧАС-МИНУТА .env
  docker compose up -d --force-recreate app
  ```

- Если сломался вход через Google после смены `PUBLIC_URL` — вернуть старый redirect URI с `:443`
  в Google Cloud Console и/или вернуть прежний `PUBLIC_URL` в `.env`, затем пересоздать контейнер.

---

## Итоговый чек-лист

- [ ] `./deploy.sh` выполнен на сервере
- [ ] Google Console: добавлен redirect URI без `:443`
- [ ] `.env`: `PUBLIC_URL` без `:443`, `COOKIE_SECURE=true`, `TRUST_PROXY=true`, `REGISTRATION_MODE=invite`
- [ ] Контейнер пересоздан: `docker compose up -d --force-recreate app`
- [ ] nginx: `server_tokens off`, дублирующие `add_header` удалены, `X-Real-IP` передаётся
- [ ] `nginx -t` и `systemctl reload nginx` выполнены
- [ ] Заголовки проверены: без дублей, `server` без версии, в `Permissions-Policy` есть `display-capture=(self)`
- [ ] Google OAuth проверен в браузере, старый redirect URI с `:443` удалён
- [ ] Регистрация закрыта (`invite`), порт `8080` снаружи закрыт
- [ ] Прокторинг проверен на тестовой работе: участник видит согласие и проходит только с демонстрацией всего экрана, снимки появляются у организатора,
  после остановки демонстрации появляется предупреждение в шапке, а задания и отправка блокируются
