package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/db"
	"live-platform/internal/logger"
	"live-platform/internal/server"
)

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		panic("加载配置失败: " + err.Error())
	}

	if err := logger.Init(logger.Config{
		Level:      cfg.Logging.Level,
		File:       cfg.Logging.File,
		MaxSize:    cfg.Logging.MaxSize,
		MaxBackups: cfg.Logging.MaxBackups,
		MaxAge:     cfg.Logging.MaxAge,
	}); err != nil {
		panic("初始化日志失败: " + err.Error())
	}
	defer logger.Sync()

	logger.Info("配置加载成功",
		zap.String("config_file", *configPath),
		zap.Int("http_port", cfg.Server.HTTPPort),
	)

	if err := db.Init(cfg.Database); err != nil {
		logger.Fatal("初始化数据库失败", zap.Error(err))
	}
	defer db.Close()

	logger.Info("数据库初始化成功",
		zap.String("host", cfg.Database.Host),
		zap.Int("port", cfg.Database.Port),
		zap.String("dbname", cfg.Database.DBName),
	)

	srv, err := server.NewServer(cfg)
	if err != nil {
		logger.Fatal("创建服务器失败", zap.Error(err))
	}

	if err := srv.Start(); err != nil {
		logger.Fatal("启动服务器失败", zap.Error(err))
	}

	logger.Info("直播平台服务启动完成")
	logger.Info("推流端地址: /pusher/pusher.html")
	logger.Info("播放器地址: /player/player.html")
	logger.Info("API文档: /api/v1/")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	<-quit

	logger.Info("收到关闭信号，开始优雅关机...")

	ctx := context.Background()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("服务器关闭异常", zap.Error(err))
	}

	logger.Info("服务已完全停止")
}
