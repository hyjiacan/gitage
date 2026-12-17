# syntax=docker/dockerfile:1
# ---- Stage 1: build frontend ----
FROM node:22-alpine AS web-build
RUN corepack enable
WORKDIR /src/web
COPY web/package.json web/yarn.lock ./
RUN yarn install --frozen-lockfile --network-timeout 600000
COPY web/ ./
RUN yarn build

# ---- Stage 2: build Go binary (embeds web/dist) ----
FROM golang:1.26-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-build /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/gitage ./cmd/gitage

# ---- Stage 3: runtime ----
FROM alpine:3.21
RUN apk add --no-cache git ca-certificates tzdata && adduser -D -H -u 10001 gitage
WORKDIR /app
COPY --from=go-build /out/gitage /usr/local/bin/gitage
COPY config.example.yaml /app/config.example.yaml
RUN mkdir -p /app/projects /app/repos /app/logs /app/data && chown -R gitage:gitage /app
USER gitage
EXPOSE 1997
VOLUME ["/app/projects", "/app/data", "/app/config"]
ENTRYPOINT ["gitage"]
CMD ["--config", "/app/config/config.yaml"]
