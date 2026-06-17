FROM golang:1.21-alpine AS builder

WORKDIR /app

RUN apk add --no-cache git gcc musl-dev

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o live-server ./cmd/server/main.go

FROM alpine:3.19

RUN apk add --no-cache \
    ffmpeg \
    tzdata \
    ca-certificates \
    curl \
    && rm -rf /var/cache/apk/*

ENV TZ=Asia/Shanghai
ENV LANG=C.UTF-8

WORKDIR /app

COPY --from=builder /app/live-server /app/live-server
COPY config.yaml /app/config.yaml
COPY database/schema.sql /app/database/schema.sql
COPY web/ /app/web/

RUN mkdir -p /app/data/hls /app/data/dash /app/data/recordings /app/data/tmp /app/logs

EXPOSE 8080 3478/udp 3478/tcp 3479/tcp

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD curl -f http://localhost:8080/health || exit 1

CMD ["/app/live-server", "--config", "/app/config.yaml"]
