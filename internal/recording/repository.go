package recording

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"live-platform/internal/db"
	"live-platform/internal/models"
)

// Repository 录制数据仓库
type Repository struct {
}

// NewRepository 创建新的仓库
func NewRepository() *Repository {
	return &Repository{}
}

// CreateRecording 创建录制记录
func (r *Repository) CreateRecording(ctx context.Context, recording *models.Recording) error {
	sql := `
		INSERT INTO recordings (
			room_id, session_id, recording_id, title, file_path, file_name,
			file_size, duration, resolution, format, storage_type, object_key,
			bucket_name, status, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		recording.RoomID,
		recording.SessionID,
		recording.RecordingID,
		recording.Title,
		recording.FilePath,
		recording.FileName,
		recording.FileSize,
		recording.Duration,
		recording.Resolution,
		recording.Format,
		recording.StorageType,
		recording.ObjectKey,
		recording.BucketName,
		recording.Status,
		recording.CreatedAt,
		recording.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	recording.ID = id
	return nil
}

// UpdateRecordingStatus 更新录制状态
func (r *Repository) UpdateRecordingStatus(ctx context.Context, recordingID string, status string, fileSize *int64) error {
	sql := `
		UPDATE recordings
		SET status = $1, updated_at = $2
	`

	args := []interface{}{status, time.Now()}
	argIdx := 3

	if fileSize != nil {
		sql += ", file_size = $" + strconv.Itoa(argIdx)
		args = append(args, *fileSize)
		argIdx++
	}

	sql += " WHERE recording_id = $" + strconv.Itoa(argIdx)
	args = append(args, recordingID)

	_, err := db.Exec(ctx, sql, args...)
	return err
}

// UpdateRecordingUploadInfo 更新录制上传信息
func (r *Repository) UpdateRecordingUploadInfo(ctx context.Context, recordingID string,
	objectKey, bucketName, downloadURL, previewURL string) error {

	sql := `
		UPDATE recordings
		SET object_key = $1, bucket_name = $2, download_url = $3, preview_url = $4,
		    storage_type = $5, status = $6, updated_at = $7
		WHERE recording_id = $8
	`

	_, err := db.Exec(ctx, sql,
		objectKey,
		bucketName,
		downloadURL,
		previewURL,
		models.StorageTypeMinIO,
		models.RecordingStatusReady,
		time.Now(),
		recordingID,
	)

	return err
}

// GetRecordingByID 根据ID获取录制
func (r *Repository) GetRecordingByID(ctx context.Context, recordingID string) (*models.Recording, error) {
	sql := `
		SELECT id, room_id, session_id, recording_id, title, file_path, file_name,
		       file_size, duration, resolution, format, storage_type, object_key,
		       bucket_name, download_url, preview_url, status, created_at, updated_at
		FROM recordings
		WHERE recording_id = $1 AND deleted_at IS NULL
	`

	var recording models.Recording
	err := db.QueryRow(ctx, sql, recordingID).Scan(
		&recording.ID,
		&recording.RoomID,
		&recording.SessionID,
		&recording.RecordingID,
		&recording.Title,
		&recording.FilePath,
		&recording.FileName,
		&recording.FileSize,
		&recording.Duration,
		&recording.Resolution,
		&recording.Format,
		&recording.StorageType,
		&recording.ObjectKey,
		&recording.BucketName,
		&recording.DownloadURL,
		&recording.PreviewURL,
		&recording.Status,
		&recording.CreatedAt,
		&recording.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &recording, nil
}

// GetRecordingsByRoom 获取房间的录制列表
func (r *Repository) GetRecordingsByRoom(ctx context.Context, roomID string, status string, limit, offset int) ([]models.Recording, int, error) {
	args := make([]interface{}, 0)
	argIdx := 1

	countSQL := `
		SELECT COUNT(*) FROM recordings
		WHERE room_id = $1 AND deleted_at IS NULL
	`
	args = append(args, roomID)
	argIdx++

	if status != "" {
		countSQL += " AND status = $" + strconv.Itoa(argIdx)
		args = append(args, status)
		argIdx++
	}

	var total int
	err := db.QueryRow(ctx, countSQL, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	sql := `
		SELECT id, room_id, session_id, recording_id, title, file_path, file_name,
		       file_size, duration, resolution, format, storage_type, object_key,
		       bucket_name, download_url, preview_url, status, created_at, updated_at
		FROM recordings
		WHERE room_id = $1 AND deleted_at IS NULL
	`

	args = args[:1]
	argIdx = 2

	if status != "" {
		sql += " AND status = $" + strconv.Itoa(argIdx)
		args = append(args, status)
		argIdx++
	}

	sql += " ORDER BY created_at DESC LIMIT $" + strconv.Itoa(argIdx)
	args = append(args, limit)
	argIdx++

	sql += " OFFSET $" + strconv.Itoa(argIdx)
	args = append(args, offset)

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	recordings, err := r.scanRecordings(rows)
	if err != nil {
		return nil, 0, err
	}

	return recordings, total, nil
}

// GetRecordingsByStatus 获取指定状态的录制
func (r *Repository) GetRecordingsByStatus(ctx context.Context, status string, limit int) ([]models.Recording, error) {
	sql := `
		SELECT id, room_id, session_id, recording_id, title, file_path, file_name,
		       file_size, duration, resolution, format, storage_type, object_key,
		       bucket_name, download_url, preview_url, status, created_at, updated_at
		FROM recordings
		WHERE status = $1 AND deleted_at IS NULL
		ORDER BY created_at ASC
		LIMIT $2
	`

	rows, err := db.Query(ctx, sql, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanRecordings(rows)
}

// GetExpiredRecordings 获取过期的录制
func (r *Repository) GetExpiredRecordings(ctx context.Context, retentionDays int) ([]models.Recording, error) {
	cutoffDate := time.Now().AddDate(0, 0, -retentionDays)

	sql := `
		SELECT id, room_id, session_id, recording_id, title, file_path, file_name,
		       file_size, duration, resolution, format, storage_type, object_key,
		       bucket_name, download_url, preview_url, status, created_at, updated_at
		FROM recordings
		WHERE created_at < $1 AND deleted_at IS NULL
		ORDER BY created_at ASC
	`

	rows, err := db.Query(ctx, sql, cutoffDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanRecordings(rows)
}

// DeleteRecording 软删除录制
func (r *Repository) DeleteRecording(ctx context.Context, recordingID string) error {
	sql := `
		UPDATE recordings
		SET deleted_at = $1, updated_at = $1, status = $2
		WHERE recording_id = $3
	`

	_, err := db.Exec(ctx, sql, time.Now(), models.RecordingStatusFailed, recordingID)
	return err
}

// PermanentlyDeleteRecording 永久删除录制
func (r *Repository) PermanentlyDeleteRecording(ctx context.Context, recordingID string) error {
	sql := `DELETE FROM recordings WHERE recording_id = $1`
	_, err := db.Exec(ctx, sql, recordingID)
	return err
}

// scanRecordings 扫描录制行
func (r *Repository) scanRecordings(rows pgx.Rows) ([]models.Recording, error) {
	var recordings []models.Recording

	for rows.Next() {
		var recording models.Recording
		err := rows.Scan(
			&recording.ID,
			&recording.RoomID,
			&recording.SessionID,
			&recording.RecordingID,
			&recording.Title,
			&recording.FilePath,
			&recording.FileName,
			&recording.FileSize,
			&recording.Duration,
			&recording.Resolution,
			&recording.Format,
			&recording.StorageType,
			&recording.ObjectKey,
			&recording.BucketName,
			&recording.DownloadURL,
			&recording.PreviewURL,
			&recording.Status,
			&recording.CreatedAt,
			&recording.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		recordings = append(recordings, recording)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return recordings, nil
}

// UpdateRecordingDuration 更新录制时长
func (r *Repository) UpdateRecordingDuration(ctx context.Context, recordingID string, duration int) error {
	sql := `
		UPDATE recordings
		SET duration = $1, updated_at = $2
		WHERE recording_id = $3
	`

	_, err := db.Exec(ctx, sql, duration, time.Now(), recordingID)
	return err
}

// GetRecordingStats 获取录制统计
func (r *Repository) GetRecordingStats(ctx context.Context, roomID string, startTime, endTime time.Time) (int, int64, error) {
	sql := `
		SELECT COUNT(*), COALESCE(SUM(file_size), 0)
		FROM recordings
		WHERE room_id = $1 AND created_at >= $2 AND created_at <= $3
		AND deleted_at IS NULL
	`

	var count int
	var totalSize int64

	err := db.QueryRow(ctx, sql, roomID, startTime, endTime).Scan(&count, &totalSize)
	if err != nil {
		return 0, 0, err
	}

	return count, totalSize, nil
}
