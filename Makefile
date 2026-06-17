.PHONY: build run test tidy clean docker-build docker-up docker-down fmt vet help

APP_NAME=live-server
MAIN_PATH=./cmd/server/main.go
BIN_DIR=./bin

VERSION?=1.0.0
BUILD_TIME?=$(shell date -u '+%Y-%m-%d_%H:%M:%S')
GIT_COMMIT?=$(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS=-ldflags "-s -w -X main.Version=$(VERSION) -X main.BuildTime=$(BUILD_TIME) -X main.GitCommit=$(GIT_COMMIT)"

help:
	@echo "可用命令:"
	@echo "  make build       - 编译二进制文件"
	@echo "  make run         - 本地运行"
	@echo "  make tidy        - 整理依赖"
	@echo "  make fmt         - 格式化代码"
	@echo "  make vet         - 代码检查"
	@echo "  make test        - 运行测试"
	@echo "  make clean       - 清理构建产物"
	@echo "  make docker-build - 构建Docker镜像"
	@echo "  make docker-up   - 启动Docker Compose"
	@echo "  make docker-down - 停止Docker Compose"
	@echo "  make init-db     - 初始化数据库"
	@echo "  make init-dir    - 初始化数据目录"

init-dir:
	@mkdir -p $(BIN_DIR)
	@mkdir -p data/hls data/dash data/recordings data/tmp logs

tidy:
	@go mod tidy
	@go mod verify

fmt:
	@find . -name '*.go' -not -path './vendor/*' -exec gofmt -w {} \;
	@echo "代码格式化完成"

vet:
	@go vet ./...
	@echo "代码检查完成"

test:
	@go test -v -race ./...

build: init-dir tidy fmt vet
	@echo "编译 $(APP_NAME) v$(VERSION) ..."
	@CGO_ENABLED=0 go build $(LDFLAGS) -o $(BIN_DIR)/$(APP_NAME) $(MAIN_PATH)
	@echo "编译完成: $(BIN_DIR)/$(APP_NAME)"

build-linux: init-dir tidy fmt vet
	@echo "交叉编译 Linux 版本..."
	@CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(BIN_DIR)/$(APP_NAME)-linux-amd64 $(MAIN_PATH)
	@echo "编译完成: $(BIN_DIR)/$(APP_NAME)-linux-amd64"

run: init-dir
	@go run $(MAIN_PATH) --config config.yaml

init-db:
	@echo "初始化数据库..."
	@psql -h localhost -U postgres -d live_platform -f database/schema.sql
	@echo "数据库初始化完成"

docker-build:
	@echo "构建Docker镜像..."
	@docker build -t live-platform:$(VERSION) .
	@docker tag live-platform:$(VERSION) live-platform:latest
	@echo "镜像构建完成: live-platform:$(VERSION)"

docker-up: init-dir
	@echo "启动Docker Compose..."
	@docker-compose up -d
	@echo "服务已启动"
	@echo "  - HTTP: http://localhost:8080"
	@echo "  - MinIO控制台: http://localhost:9001"
	@echo "  - 推流端: http://localhost:8080/pusher/pusher.html"
	@echo "  - 播放器: http://localhost:8080/player/player.html"

docker-down:
	@echo "停止Docker Compose..."
	@docker-compose down
	@echo "服务已停止"

docker-logs:
	@docker-compose logs -f

docker-restart: docker-down docker-up

clean:
	@echo "清理构建产物..."
	@rm -rf $(BIN_DIR)
	@go clean
	@echo "清理完成"

clean-all: clean
	@echo "清理所有数据..."
	@rm -rf data/* logs/*
	@docker-compose down -v
	@echo "清理完成"

install-deps:
	@echo "安装系统依赖..."
	@echo "请确保已安装: ffmpeg, postgresql-client"
	@go install golang.org/x/tools/gopls@latest
	@go install github.com/gin-gonic/gin@latest
	@echo "依赖安装完成"

check: fmt vet test
	@echo "所有检查通过"
