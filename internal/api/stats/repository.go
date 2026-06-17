package stats

import (
	"context"
	"strconv"
	"time"

	"live-platform/internal/db"
	"live-platform/internal/models"
)

type StatsRepository struct{}

func NewStatsRepository() *StatsRepository {
	return &StatsRepository{}
}

func (r *StatsRepository) CreateViewSession(ctx context.Context, session *models.ViewSession) error {
	sql := `
		INSERT INTO view_sessions (room_id, session_id, viewer_id, viewer_name, viewer_ip, 
		                          protocol, initial_quality, current_quality, user_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, joined_at
	`

	return db.QueryRow(ctx, sql,
		session.RoomID,
		session.SessionID,
		session.ViewerID,
		session.ViewerName,
		session.ViewerIP,
		session.Protocol,
		session.InitialQuality,
		session.CurrentQuality,
		session.UserAgent,
	).Scan(&session.ID, &session.JoinedAt)
}

func (r *StatsRepository) GetActiveViewSession(ctx context.Context, roomID, viewerID string) (*models.ViewSession, error) {
	sql := `
		SELECT id, room_id, session_id, viewer_id, viewer_name, viewer_ip, protocol,
		       initial_quality, current_quality, watch_duration, user_agent, joined_at, left_at
		FROM view_sessions
		WHERE room_id = $1 AND viewer_id = $2 AND left_at IS NULL
		ORDER BY joined_at DESC
		LIMIT 1
	`

	session := &models.ViewSession{}
	err := db.QueryRow(ctx, sql, roomID, viewerID).Scan(
		&session.ID,
		&session.RoomID,
		&session.SessionID,
		&session.ViewerID,
		&session.ViewerName,
		&session.ViewerIP,
		&session.Protocol,
		&session.InitialQuality,
		&session.CurrentQuality,
		&session.WatchDuration,
		&session.UserAgent,
		&session.JoinedAt,
		&session.LeftAt,
	)
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (r *StatsRepository) UpdateViewSessionHeartbeat(ctx context.Context, sessionID int64, quality string, duration int) error {
	sql := `
		UPDATE view_sessions
		SET current_quality = $1, watch_duration = watch_duration + $2
		WHERE id = $3
	`

	_, err := db.Exec(ctx, sql, quality, duration, sessionID)
	return err
}

func (r *StatsRepository) EndViewSession(ctx context.Context, sessionID int64, leftAt time.Time) error {
	sql := `
		UPDATE view_sessions
		SET left_at = $1
		WHERE id = $2
	`

	_, err := db.Exec(ctx, sql, leftAt, sessionID)
	return err
}

func (r *StatsRepository) GetCurrentViewers(ctx context.Context, roomID string) ([]*models.ViewSession, int64, error) {
	sql := `
		SELECT id, room_id, session_id, viewer_id, viewer_name, viewer_ip, protocol,
		       initial_quality, current_quality, watch_duration, user_agent, joined_at
		FROM view_sessions
		WHERE room_id = $1 AND left_at IS NULL
		ORDER BY joined_at DESC
	`

	rows, err := db.Query(ctx, sql, roomID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	sessions := make([]*models.ViewSession, 0)
	for rows.Next() {
		session := &models.ViewSession{}
		err := rows.Scan(
			&session.ID,
			&session.RoomID,
			&session.SessionID,
			&session.ViewerID,
			&session.ViewerName,
			&session.ViewerIP,
			&session.Protocol,
			&session.InitialQuality,
			&session.CurrentQuality,
			&session.WatchDuration,
			&session.UserAgent,
			&session.JoinedAt,
		)
		if err != nil {
			return nil, 0, err
		}
		sessions = append(sessions, session)
	}

	return sessions, int64(len(sessions)), nil
}

type CurrentStats struct {
	ViewerCount    int64     `json:"viewer_count"`
	PeakViewers    int       `json:"peak_viewers"`
	TotalDuration  int64     `json:"total_duration"`
	AvgWatchTime   float64   `json:"avg_watch_time"`
	ActiveSession  string    `json:"active_session"`
	StartedAt      time.Time `json:"started_at"`
	Resolution     string    `json:"resolution"`
	Bitrate        int64     `json:"bitrate"`
}

func (r *StatsRepository) GetCurrentStats(ctx context.Context, roomID string) (*CurrentStats, error) {
	sql := `
		SELECT 
			(SELECT COUNT(*) FROM view_sessions vs WHERE vs.room_id = $1 AND vs.left_at IS NULL) as viewer_count,
			COALESCE(ss.peak_viewers, 0) as peak_viewers,
			COALESCE(SUM(vs.watch_duration), 0) as total_duration,
			COALESCE(AVG(vs.watch_duration), 0) as avg_watch_time,
			ss.session_id,
			ss.started_at,
			ss.resolution,
			ss.bitrate
		FROM stream_sessions ss
		LEFT JOIN view_sessions vs ON vs.session_id = ss.session_id
		WHERE ss.room_id = $1 AND ss.status = 'active'
		GROUP BY ss.id, ss.peak_viewers, ss.session_id, ss.started_at, ss.resolution, ss.bitrate
		LIMIT 1
	`

	stats := &CurrentStats{}
	err := db.QueryRow(ctx, sql, roomID).Scan(
		&stats.ViewerCount,
		&stats.PeakViewers,
		&stats.TotalDuration,
		&stats.AvgWatchTime,
		&stats.ActiveSession,
		&stats.StartedAt,
		&stats.Resolution,
		&stats.Bitrate,
	)
	if err != nil {
		return nil, err
	}
	return stats, nil
}

func (r *StatsRepository) GetDailyStats(ctx context.Context, roomID string, startDate, endDate time.Time) ([]*models.DailyStats, error) {
	sql := `
		SELECT id, room_id, date, total_viewers, total_view_duration, peak_viewers, live_count, created_at, updated_at
		FROM daily_stats
		WHERE room_id = $1 AND date >= $2 AND date <= $3
		ORDER BY date DESC
	`

	rows, err := db.Query(ctx, sql, roomID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stats := make([]*models.DailyStats, 0)
	for rows.Next() {
		ds := &models.DailyStats{}
		err := rows.Scan(
			&ds.ID,
			&ds.RoomID,
			&ds.Date,
			&ds.TotalViewers,
			&ds.TotalViewDuration,
			&ds.PeakViewers,
			&ds.LiveCount,
			&ds.CreatedAt,
			&ds.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		stats = append(stats, ds)
	}

	return stats, nil
}

type QualitySwitchQuery struct {
	RoomID   string
	ViewerID string
	Page     int
	PageSize int
}

func (r *StatsRepository) GetQualitySwitchLogs(ctx context.Context, query QualitySwitchQuery) ([]*models.QualitySwitchLog, int64, error) {
	var conditions []string
	var args []interface{}
	argIdx := 1

	if query.RoomID != "" {
		conditions = append(conditions, "room_id = $"+strconv.Itoa(argIdx))
		args = append(args, query.RoomID)
		argIdx++
	}

	if query.ViewerID != "" {
		conditions = append(conditions, "viewer_id = $"+strconv.Itoa(argIdx))
		args = append(args, query.ViewerID)
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + joinConditions(conditions)
	}

	countSql := "SELECT COUNT(*) FROM quality_switch_logs" + whereClause
	var total int64
	err := db.QueryRow(ctx, countSql, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	offset := (query.Page - 1) * query.PageSize
	sql := `
		SELECT id, view_session_id, viewer_id, room_id, from_quality, to_quality, reason, bandwidth_bps, buffer_level, created_at
		FROM quality_switch_logs
	` + whereClause + `
		ORDER BY created_at DESC
		LIMIT $` + strconv.Itoa(argIdx) + ` OFFSET $` + strconv.Itoa(argIdx+1)
	args = append(args, query.PageSize, offset)

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := make([]*models.QualitySwitchLog, 0)
	for rows.Next() {
		log := &models.QualitySwitchLog{}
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
			return nil, 0, err
		}
		logs = append(logs, log)
	}

	return logs, total, nil
}

func (r *StatsRepository) CreateQualitySwitchLog(ctx context.Context, log *models.QualitySwitchLog) error {
	sql := `
		INSERT INTO quality_switch_logs (view_session_id, viewer_id, room_id, from_quality, to_quality, reason, bandwidth_bps, buffer_level)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at
	`

	return db.QueryRow(ctx, sql,
		log.ViewSessionID,
		log.ViewerID,
		log.RoomID,
		log.FromQuality,
		log.ToQuality,
		log.Reason,
		log.BandwidthBps,
		log.BufferLevel,
	).Scan(&log.ID, &log.CreatedAt)
}

type OverviewStats struct {
	TotalRooms        int64 `json:"total_rooms"`
	LiveRooms         int64 `json:"live_rooms"`
	TotalViewers      int64 `json:"total_viewers"`
	TotalViewDuration int64 `json:"total_view_duration"`
	TodayNewViewers   int64 `json:"today_new_viewers"`
	TodayLiveCount    int64 `json:"today_live_count"`
}

func (r *StatsRepository) GetOverviewStats(ctx context.Context) (*OverviewStats, error) {
	today := time.Now().Format("2006-01-02")

	sql := `
		SELECT
			(SELECT COUNT(*) FROM rooms) as total_rooms,
			(SELECT COUNT(*) FROM rooms WHERE status = 'live') as live_rooms,
			(SELECT COUNT(DISTINCT viewer_id) FROM view_sessions) as total_viewers,
			COALESCE((SELECT SUM(watch_duration) FROM view_sessions), 0) as total_view_duration,
			(SELECT COUNT(DISTINCT viewer_id) FROM view_sessions WHERE DATE(joined_at) = $1) as today_new_viewers,
			(SELECT COUNT(*) FROM stream_sessions WHERE DATE(created_at) = $1) as today_live_count
	`

	stats := &OverviewStats{}
	err := db.QueryRow(ctx, sql, today).Scan(
		&stats.TotalRooms,
		&stats.LiveRooms,
		&stats.TotalViewers,
		&stats.TotalViewDuration,
		&stats.TodayNewViewers,
		&stats.TodayLiveCount,
	)
	if err != nil {
		return nil, err
	}
	return stats, nil
}

func (r *StatsRepository) UpsertDailyStats(ctx context.Context, roomID string, date time.Time) error {
	sql := `
		INSERT INTO daily_stats (room_id, date, total_viewers, total_view_duration, peak_viewers, live_count)
		SELECT 
			$1,
			$2,
			COUNT(DISTINCT vs.viewer_id),
			COALESCE(SUM(vs.watch_duration), 0),
			COALESCE(MAX(ss.peak_viewers), 0),
			COUNT(DISTINCT ss.id)
		FROM stream_sessions ss
		LEFT JOIN view_sessions vs ON vs.session_id = ss.session_id
		WHERE ss.room_id = $1 AND DATE(ss.created_at) = $2
		ON CONFLICT (room_id, date) DO UPDATE SET
			total_viewers = EXCLUDED.total_viewers,
			total_view_duration = EXCLUDED.total_view_duration,
			peak_viewers = EXCLUDED.peak_viewers,
			live_count = EXCLUDED.live_count,
			updated_at = CURRENT_TIMESTAMP
	`

	_, err := db.Exec(ctx, sql, roomID, date)
	return err
}

func (r *StatsRepository) UpdateStreamSessionViewerCount(ctx context.Context, sessionID string, viewerCount int, peakViewers int) error {
	sql := `
		UPDATE stream_sessions
		SET viewer_count = $1, peak_viewers = GREATEST(peak_viewers, $2)
		WHERE session_id = $3
	`

	_, err := db.Exec(ctx, sql, viewerCount, peakViewers, sessionID)
	return err
}

func joinConditions(conditions []string) string {
	result := ""
	for i, cond := range conditions {
		if i > 0 {
			result += " AND "
		}
		result += cond
	}
	return result
}
