package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
)

var defaultPool *pgxpool.Pool

// Pool 返回默认数据库连接池
func Pool() *pgxpool.Pool {
	return defaultPool
}

// GetPool 获取数据库连接池
func GetPool() *pgxpool.Pool {
	return defaultPool
}

// Init 初始化数据库连接池
func Init(cfg config.DatabaseConfig) error {
	poolConfig, err := pgxpool.ParseConfig(cfg.DSN())
	if err != nil {
		return fmt.Errorf("解析数据库配置失败: %w", err)
	}

	poolConfig.MaxConns = int32(cfg.MaxOpenConns)
	poolConfig.MinConns = int32(cfg.MaxIdleConns)
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute
	poolConfig.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return fmt.Errorf("创建数据库连接池失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return fmt.Errorf("数据库连接测试失败: %w", err)
	}

	defaultPool = pool

	logger.Info("数据库连接池初始化成功",
		zap.String("host", cfg.Host),
		zap.Int("port", cfg.Port),
		zap.String("dbname", cfg.DBName),
		zap.Int("max_conns", cfg.MaxOpenConns),
	)

	return nil
}

// Close 关闭数据库连接池
func Close() {
	if defaultPool != nil {
		defaultPool.Close()
		logger.Info("数据库连接池已关闭")
	}
}

// Exec 执行SQL语句
func Exec(ctx context.Context, sql string, args ...interface{}) (int64, error) {
	result, err := defaultPool.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

// QueryRow 查询单行
func QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row {
	return defaultPool.QueryRow(ctx, sql, args...)
}

// Query 查询多行
func Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error) {
	return defaultPool.Query(ctx, sql, args...)
}

// Begin 开始事务
func Begin(ctx context.Context) (pgx.Tx, error) {
	return defaultPool.Begin(ctx)
}
