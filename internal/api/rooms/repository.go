package rooms

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"live-platform/internal/db"
	"live-platform/internal/models"
)

type RoomRepository struct{}

func NewRoomRepository() *RoomRepository {
	return &RoomRepository{}
}

func (r *RoomRepository) Create(ctx context.Context, room *models.Room) error {
	sql := `
		INSERT INTO rooms (room_id, title, description, owner_id, owner_name, status, cover_url, max_viewers, is_recorded)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at, updated_at
	`

	return db.QueryRow(ctx, sql,
		room.RoomID,
		room.Title,
		room.Description,
		room.OwnerID,
		room.OwnerName,
		room.Status,
		room.CoverURL,
		room.MaxViewers,
		room.IsRecorded,
	).Scan(&room.ID, &room.CreatedAt, &room.UpdatedAt)
}

func (r *RoomRepository) GetByRoomID(ctx context.Context, roomID string) (*models.Room, error) {
	sql := `
		SELECT id, room_id, title, description, owner_id, owner_name, status, cover_url, 
		       max_viewers, is_recorded, created_at, updated_at, started_at, ended_at
		FROM rooms 
		WHERE room_id = $1
	`

	room := &models.Room{}
	err := db.QueryRow(ctx, sql, roomID).Scan(
		&room.ID,
		&room.RoomID,
		&room.Title,
		&room.Description,
		&room.OwnerID,
		&room.OwnerName,
		&room.Status,
		&room.CoverURL,
		&room.MaxViewers,
		&room.IsRecorded,
		&room.CreatedAt,
		&room.UpdatedAt,
		&room.StartedAt,
		&room.EndedAt,
	)
	if err != nil {
		return nil, err
	}
	return room, nil
}

type RoomListQuery struct {
	OwnerID  string
	Status   string
	Page     int
	PageSize int
}

func (r *RoomRepository) List(ctx context.Context, query RoomListQuery) ([]*models.Room, int64, error) {
	var conditions []string
	var args []interface{}
	argIdx := 1

	if query.OwnerID != "" {
		conditions = append(conditions, "owner_id = $"+string(rune('0'+argIdx)))
		args = append(args, query.OwnerID)
		argIdx++
	}

	if query.Status != "" {
		conditions = append(conditions, "status = $"+string(rune('0'+argIdx)))
		args = append(args, query.Status)
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + joinConditions(conditions)
	}

	countSql := "SELECT COUNT(*) FROM rooms" + whereClause
	var total int64
	err := db.QueryRow(ctx, countSql, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	offset := (query.Page - 1) * query.PageSize
	sql := `
		SELECT id, room_id, title, description, owner_id, owner_name, status, cover_url,
		       max_viewers, is_recorded, created_at, updated_at, started_at, ended_at
		FROM rooms
	` + whereClause + `
		ORDER BY created_at DESC
		LIMIT $` + strconv.Itoa(argIdx) + ` OFFSET $` + strconv.Itoa(argIdx+1)
	args = append(args, query.PageSize, offset)

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	rooms := make([]*models.Room, 0)
	for rows.Next() {
		room := &models.Room{}
		err := rows.Scan(
			&room.ID,
			&room.RoomID,
			&room.Title,
			&room.Description,
			&room.OwnerID,
			&room.OwnerName,
			&room.Status,
			&room.CoverURL,
			&room.MaxViewers,
			&room.IsRecorded,
			&room.CreatedAt,
			&room.UpdatedAt,
			&room.StartedAt,
			&room.EndedAt,
		)
		if err != nil {
			return nil, 0, err
		}
		rooms = append(rooms, room)
	}

	return rooms, total, nil
}

func (r *RoomRepository) Update(ctx context.Context, room *models.Room) error {
	sql := `
		UPDATE rooms 
		SET title = $1, description = $2, cover_url = $3, max_viewers = $4, is_recorded = $5
		WHERE room_id = $6
		RETURNING updated_at
	`

	return db.QueryRow(ctx, sql,
		room.Title,
		room.Description,
		room.CoverURL,
		room.MaxViewers,
		room.IsRecorded,
		room.RoomID,
	).Scan(&room.UpdatedAt)
}

func (r *RoomRepository) UpdateStatus(ctx context.Context, roomID string, status string, startTime, endTime *time.Time) error {
	sql := `
		UPDATE rooms 
		SET status = $1, started_at = COALESCE($2, started_at), ended_at = COALESCE($3, ended_at)
		WHERE room_id = $4
	`

	_, err := db.Exec(ctx, sql, status, startTime, endTime, roomID)
	return err
}

func (r *RoomRepository) Delete(ctx context.Context, roomID string) error {
	sql := "DELETE FROM rooms WHERE room_id = $1"
	_, err := db.Exec(ctx, sql, roomID)
	return err
}

func (r *RoomRepository) CreateStreamSession(ctx context.Context, session *models.StreamSession) error {
	sql := `
		INSERT INTO stream_sessions (room_id, session_id, stream_key, status)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at
	`

	return db.QueryRow(ctx, sql,
		session.RoomID,
		session.SessionID,
		session.StreamKey,
		session.Status,
	).Scan(&session.ID, &session.CreatedAt, &session.UpdatedAt)
}

func (r *RoomRepository) GetActiveStreamSession(ctx context.Context, roomID string) (*models.StreamSession, error) {
	sql := `
		SELECT id, room_id, session_id, stream_key, status, resolution, video_codec, audio_codec,
		       bitrate, fps, duration, viewer_count, peak_viewers, created_at, updated_at, started_at, ended_at
		FROM stream_sessions 
		WHERE room_id = $1 AND status IN ('waiting', 'active')
		ORDER BY created_at DESC
		LIMIT 1
	`

	session := &models.StreamSession{}
	err := db.QueryRow(ctx, sql, roomID).Scan(
		&session.ID,
		&session.RoomID,
		&session.SessionID,
		&session.StreamKey,
		&session.Status,
		&session.Resolution,
		&session.VideoCodec,
		&session.AudioCodec,
		&session.Bitrate,
		&session.FPS,
		&session.Duration,
		&session.ViewerCount,
		&session.PeakViewers,
		&session.CreatedAt,
		&session.UpdatedAt,
		&session.StartedAt,
		&session.EndedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return session, nil
}

func (r *RoomRepository) UpdateStreamSessionStatus(ctx context.Context, sessionID string, status string, startTime *time.Time) error {
	sql := `
		UPDATE stream_sessions 
		SET status = $1, started_at = COALESCE($2, started_at)
		WHERE session_id = $3
	`

	_, err := db.Exec(ctx, sql, status, startTime, sessionID)
	return err
}

func (r *RoomRepository) EndStreamSession(ctx context.Context, sessionID string, endTime time.Time) error {
	sql := `
		UPDATE stream_sessions 
		SET status = 'ended', ended_at = $1
		WHERE session_id = $2
	`

	_, err := db.Exec(ctx, sql, endTime, sessionID)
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
