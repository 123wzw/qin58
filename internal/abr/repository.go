package abr

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"live-platform/internal/db"
	"live-platform/internal/models"
)

// Repository ABR数据仓库
type Repository struct {
}

// NewRepository 创建新的仓库
func NewRepository() *Repository {
	return &Repository{}
}

// SaveSwitchLog 保存切换日志
func (r *Repository) SaveSwitchLog(ctx context.Context, log *models.QualitySwitchLog) error {
	sql := `
		INSERT INTO quality_switch_logs (
			view_session_id, viewer_id, room_id, from_quality, to_quality,
			reason, bandwidth_bps, buffer_level, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		log.ViewSessionID,
		log.ViewerID,
		log.RoomID,
		log.FromQuality,
		log.ToQuality,
		log.Reason,
		log.BandwidthBps,
		log.BufferLevel,
		log.CreatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	log.ID = id
	return nil
}

// GetSwitchLogs 获取切换日志
func (r *Repository) GetSwitchLogs(ctx context.Context, roomID string, viewerID string, limit, offset int) ([]models.QualitySwitchLog, error) {
	sql := `
		SELECT id, view_session_id, viewer_id, room_id, from_quality, to_quality,
		       reason, bandwidth_bps, buffer_level, created_at
		FROM quality_switch_logs
		WHERE 1=1
	`

	args := make([]interface{}, 0)
	argIdx := 1

	if roomID != "" {
		sql += " AND room_id = $" + strconv.Itoa(argIdx)
		args = append(args, roomID)
		argIdx++
	}

	if viewerID != "" {
		sql += " AND viewer_id = $" + strconv.Itoa(argIdx)
		args = append(args, viewerID)
		argIdx++
	}

	sql += " ORDER BY created_at DESC LIMIT $" + strconv.Itoa(argIdx)
	args = append(args, limit)
	argIdx++

	sql += " OFFSET $" + strconv.Itoa(argIdx)
	args = append(args, offset)

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanSwitchLogs(rows)
}

// GetSwitchLogsBySession 获取指定会话的切换日志
func (r *Repository) GetSwitchLogsBySession(ctx context.Context, viewSessionID int64) ([]models.QualitySwitchLog, error) {
	sql := `
		SELECT id, view_session_id, viewer_id, room_id, from_quality, to_quality,
		       reason, bandwidth_bps, buffer_level, created_at
		FROM quality_switch_logs
		WHERE view_session_id = $1
		ORDER BY created_at ASC
	`

	rows, err := db.Query(ctx, sql, viewSessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanSwitchLogs(rows)
}

// GetSwitchStats 获取切换统计
func (r *Repository) GetSwitchStats(ctx context.Context, roomID string, startTime, endTime time.Time) (map[string]int, int, error) {
	sql := `
		SELECT from_quality, to_quality, COUNT(*) as count
		FROM quality_switch_logs
		WHERE room_id = $1 AND created_at >= $2 AND created_at <= $3
		GROUP BY from_quality, to_quality
	`

	rows, err := db.Query(ctx, sql, roomID, startTime, endTime)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	stats := make(map[string]int)
	total := 0

	for rows.Next() {
		var from, to string
		var count int
		if err := rows.Scan(&from, &to, &count); err != nil {
			return nil, 0, err
		}
		key := from + "->" + to
		stats[key] = count
		total += count
	}

	return stats, total, nil
}

// scanSwitchLogs 扫描切换日志行
func (r *Repository) scanSwitchLogs(rows pgx.Rows) ([]models.QualitySwitchLog, error) {
	var logs []models.QualitySwitchLog

	for rows.Next() {
		var log models.QualitySwitchLog
		err := rows.Scan(
			&log.ID,
			&log.ViewSessionID,
			&log.ViewerID,
			&log.RoomID,
			&log.FromQuality,
			&log.ToQuality,
			&log.Reason,
			&log.BandwidthBps,
			&log.BufferLevel,
			&log.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		logs = append(logs, log)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return logs, nil
}

// SaveBandwidthReport 保存带宽报告
func (r *Repository) SaveBandwidthReport(ctx context.Context, viewerID, roomID string, bandwidthBps int64, bufferLevel float64) error {
	sql := `
		INSERT INTO bandwidth_reports (
			viewer_id, room_id, bandwidth_bps, buffer_level, created_at
		) VALUES (
			$1, $2, $3, $4, $5
		)
	`

	_, err := db.Exec(ctx, sql, viewerID, roomID, bandwidthBps, bufferLevel, time.Now())
	return err
}

// GetAverageBandwidth 获取平均带宽
func (r *Repository) GetAverageBandwidth(ctx context.Context, roomID string, window time.Duration) (int64, int, error) {
	sql := `
		SELECT AVG(bandwidth_bps), COUNT(*)
		FROM bandwidth_reports
		WHERE room_id = $1 AND created_at >= $2
	`

	cutoff := time.Now().Add(-window)

	var avgBandwidth *float64
	var count int

	err := db.QueryRow(ctx, sql, roomID, cutoff).Scan(&avgBandwidth, &count)
	if err != nil {
		return 0, 0, err
	}

	if avgBandwidth == nil {
		return 0, 0, nil
	}

	return int64(*avgBandwidth), count, nil
}
