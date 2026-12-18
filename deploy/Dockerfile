# Stage 1: Build Vue 3 SPA
FROM oven/bun:1-alpine AS web-builder
WORKDIR /repo
COPY package.json bun.lock* ./
COPY apps/web/package.json apps/web/
COPY packages/api-client/package.json packages/api-client/
RUN bun install
COPY apps/web apps/web
COPY packages/api-client packages/api-client
RUN bun --cwd apps/web build

# Stage 2: Build Go Server
FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY apps/server/go.mod apps/server/go.sum* ./
RUN go mod download
COPY apps/server ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/shared-pool ./cmd/server

# Stage 3: Minimal Runtime
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/shared-pool /app/shared-pool
COPY --from=web-builder /repo/apps/web/dist /app/web
RUN mkdir -p /data/media
EXPOSE 8080
ENV PORT=8080
ENV MEDIA_DIR=/data/media
ENV WEB_DIST_DIR=/app/web
ENTRYPOINT ["/app/shared-pool"]
