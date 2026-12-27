FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.25-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=web /web/dist ./internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache tzdata ca-certificates ffmpeg && adduser -D -u 10001 app \
    && mkdir -p /app/data/proctoring && chown -R app:app /app/data
WORKDIR /app
USER app
COPY --from=build /server /server
EXPOSE 8080
ENTRYPOINT ["/server"]
