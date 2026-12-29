FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
# Type checking runs in CI and locally; the deploy build only bundles assets.
RUN ./node_modules/.bin/vite build && node scripts/precompress.mjs

FROM golang:1.25-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# Compile the Go binary while the web stage runs: the first build has no real
# frontend assets yet, the second one embeds them from the web stage and reuses
# the build cache for everything else.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server
COPY --from=web /web/dist ./internal/web/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache tzdata ca-certificates ffmpeg && adduser -D -u 10001 app \
    && mkdir -p /app/data/proctoring && chown -R app:app /app/data
WORKDIR /app
USER app
COPY --from=build /server /server
EXPOSE 8080
ENTRYPOINT ["/server"]
