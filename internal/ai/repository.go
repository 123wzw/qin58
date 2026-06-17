package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"live-platform/internal/db"
	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// Repository AI数据仓库
type Repository struct {
}

// NewRepository 创建新的仓库
func NewRepository() *Repository {
	return &Repository{}
}

// ========== AI任务相关 ==========

// CreateAITask 创建AI任务
func (r *Repository) CreateAITask(ctx context.Context, task *models.AITask) error {
	sql := `
		INSERT INTO ai_tasks (
			task_id, recording_id, task_type, status, progress,
			progress_message, error_message, result, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		task.TaskID,
		task.RecordingID,
		task.TaskType,
		task.Status,
		task.Progress,
		task.ProgressMessage,
		task.ErrorMessage,
		task.Result,
		task.CreatedAt,
		task.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	task.ID = id
	return nil
}

// UpdateAITaskProgress 更新AI任务进度
func (r *Repository) UpdateAITaskProgress(ctx context.Context, taskID string, progress int, message string) error {
	sql := `
		UPDATE ai_tasks
		SET progress = $1, progress_message = $2, updated_at = $3
		WHERE task_id = $4
	`

	_, err := db.Exec(ctx, sql, progress, message, time.Now(), taskID)
	return err
}

// UpdateAITaskStatus 更新AI任务状态
func (r *Repository) UpdateAITaskStatus(ctx context.Context, taskID string, status string, errorMsg *string, result json.RawMessage) error {
	sql := `
		UPDATE ai_tasks
		SET status = $1, updated_at = $2
	`

	args := []interface{}{status, time.Now()}
	argIdx := 3

	if errorMsg != nil {
		sql += ", error_message = $" + strconv.Itoa(argIdx)
		args = append(args, *errorMsg)
		argIdx++
	}

	if result != nil {
		sql += ", result = $" + strconv.Itoa(argIdx)
		args = append(args, result)
		argIdx++
	}

	if status == models.AITaskStatusProcessing {
		sql += ", started_at = $" + strconv.Itoa(argIdx)
		args = append(args, time.Now())
		argIdx++
	}

	if status == models.AITaskStatusCompleted || status == models.AITaskStatusFailed {
		sql += ", completed_at = $" + strconv.Itoa(argIdx)
		args = append(args, time.Now())
		argIdx++
	}

	sql += " WHERE task_id = $" + strconv.Itoa(argIdx)
	args = append(args, taskID)

	_, err := db.Exec(ctx, sql, args...)
	return err
}

// GetAITaskByID 根据ID获取AI任务
func (r *Repository) GetAITaskByID(ctx context.Context, taskID string) (*models.AITask, error) {
	sql := `
		SELECT id, task_id, recording_id, task_type, status, progress,
		       progress_message, error_message, result, created_at, updated_at,
		       started_at, completed_at
		FROM ai_tasks
		WHERE task_id = $1
	`

	var task models.AITask
	err := db.QueryRow(ctx, sql, taskID).Scan(
		&task.ID,
		&task.TaskID,
		&task.RecordingID,
		&task.TaskType,
		&task.Status,
		&task.Progress,
		&task.ProgressMessage,
		&task.ErrorMessage,
		&task.Result,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.StartedAt,
		&task.CompletedAt,
	)

	if err != nil {
		return nil, err
	}

	return &task, nil
}

// GetAITasksByRecording 获取录制的所有AI任务
func (r *Repository) GetAITasksByRecording(ctx context.Context, recordingID string) ([]models.AITask, error) {
	sql := `
		SELECT id, task_id, recording_id, task_type, status, progress,
		       progress_message, error_message, result, created_at, updated_at,
		       started_at, completed_at
		FROM ai_tasks
		WHERE recording_id = $1
		ORDER BY created_at ASC
	`

	rows, err := db.Query(ctx, sql, recordingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanAITasks(rows)
}

// GetPendingAITasks 获取待处理的AI任务
func (r *Repository) GetPendingAITasks(ctx context.Context, limit int) ([]models.AITask, error) {
	sql := `
		SELECT id, task_id, recording_id, task_type, status, progress,
		       progress_message, error_message, result, created_at, updated_at,
		       started_at, completed_at
		FROM ai_tasks
		WHERE status = $1
		ORDER BY created_at ASC
		LIMIT $2
	`

	rows, err := db.Query(ctx, sql, models.AITaskStatusPending, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanAITasks(rows)
}

// scanAITasks 扫描AI任务行
func (r *Repository) scanAITasks(rows pgx.Rows) ([]models.AITask, error) {
	var tasks []models.AITask

	for rows.Next() {
		var task models.AITask
		err := rows.Scan(
			&task.ID,
			&task.TaskID,
			&task.RecordingID,
			&task.TaskType,
			&task.Status,
			&task.Progress,
			&task.ProgressMessage,
			&task.ErrorMessage,
			&task.Result,
			&task.CreatedAt,
			&task.UpdatedAt,
			&task.StartedAt,
			&task.CompletedAt,
		)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tasks, nil
}

// ========== 章节相关 ==========

// CreateChapter 创建章节
func (r *Repository) CreateChapter(ctx context.Context, chapter *models.Chapter) error {
	sql := `
		INSERT INTO chapters (
			recording_id, chapter_id, title, description, start_time,
			end_time, thumbnail_url, slide_image_url, frame_score,
			position, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		chapter.RecordingID,
		chapter.ChapterID,
		chapter.Title,
		chapter.Description,
		chapter.StartTime,
		chapter.EndTime,
		chapter.ThumbnailURL,
		chapter.SlideImageURL,
		chapter.FrameScore,
		chapter.Position,
		chapter.CreatedAt,
		chapter.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	chapter.ID = id
	return nil
}

// CreateChapters 批量创建章节
func (r *Repository) CreateChapters(ctx context.Context, chapters []models.Chapter) error {
	if len(chapters) == 0 {
		return nil
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	sql := `
		INSERT INTO chapters (
			recording_id, chapter_id, title, description, start_time,
			end_time, thumbnail_url, slide_image_url, frame_score,
			position, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
		) RETURNING id
	`

	for i := range chapters {
		var id int64
		err := tx.QueryRow(ctx, sql,
			chapters[i].RecordingID,
			chapters[i].ChapterID,
			chapters[i].Title,
			chapters[i].Description,
			chapters[i].StartTime,
			chapters[i].EndTime,
			chapters[i].ThumbnailURL,
			chapters[i].SlideImageURL,
			chapters[i].FrameScore,
			chapters[i].Position,
			chapters[i].CreatedAt,
			chapters[i].UpdatedAt,
		).Scan(&id)

		if err != nil {
			return err
		}

		chapters[i].ID = id
	}

	return tx.Commit(ctx)
}

// GetChaptersByRecording 获取录制的所有章节
func (r *Repository) GetChaptersByRecording(ctx context.Context, recordingID string) ([]models.Chapter, error) {
	sql := `
		SELECT id, recording_id, chapter_id, title, description, start_time,
		       end_time, thumbnail_url, slide_image_url, frame_score, position,
		       created_at, updated_at
		FROM chapters
		WHERE recording_id = $1
		ORDER BY position ASC, start_time ASC
	`

	rows, err := db.Query(ctx, sql, recordingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chapters []models.Chapter
	for rows.Next() {
		var chapter models.Chapter
		err := rows.Scan(
			&chapter.ID,
			&chapter.RecordingID,
			&chapter.ChapterID,
			&chapter.Title,
			&chapter.Description,
			&chapter.StartTime,
			&chapter.EndTime,
			&chapter.ThumbnailURL,
			&chapter.SlideImageURL,
			&chapter.FrameScore,
			&chapter.Position,
			&chapter.CreatedAt,
			&chapter.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		chapters = append(chapters, chapter)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return chapters, nil
}

// DeleteChaptersByRecording 删除录制的所有章节
func (r *Repository) DeleteChaptersByRecording(ctx context.Context, recordingID string) error {
	sql := `DELETE FROM chapters WHERE recording_id = $1`
	_, err := db.Exec(ctx, sql, recordingID)
	return err
}

// ========== 字幕相关 ==========

// CreateSubtitle 创建字幕
func (r *Repository) CreateSubtitle(ctx context.Context, subtitle *models.Subtitle) error {
	sql := `
		INSERT INTO subtitles (
			recording_id, subtitle_id, language, start_time, end_time,
			text, confidence, speaker, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		subtitle.RecordingID,
		subtitle.SubtitleID,
		subtitle.Language,
		subtitle.StartTime,
		subtitle.EndTime,
		subtitle.Text,
		subtitle.Confidence,
		subtitle.Speaker,
		subtitle.CreatedAt,
		subtitle.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	subtitle.ID = id
	return nil
}

// CreateSubtitles 批量创建字幕
func (r *Repository) CreateSubtitles(ctx context.Context, subtitles []models.Subtitle) error {
	if len(subtitles) == 0 {
		return nil
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	sql := `
		INSERT INTO subtitles (
			recording_id, subtitle_id, language, start_time, end_time,
			text, confidence, speaker, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		) RETURNING id
	`

	for i := range subtitles {
		var id int64
		err := tx.QueryRow(ctx, sql,
			subtitles[i].RecordingID,
			subtitles[i].SubtitleID,
			subtitles[i].Language,
			subtitles[i].StartTime,
			subtitles[i].EndTime,
			subtitles[i].Text,
			subtitles[i].Confidence,
			subtitles[i].Speaker,
			subtitles[i].CreatedAt,
			subtitles[i].UpdatedAt,
		).Scan(&id)

		if err != nil {
			return err
		}

		subtitles[i].ID = id
	}

	return tx.Commit(ctx)
}

// GetSubtitlesByRecording 获取录制的所有字幕
func (r *Repository) GetSubtitlesByRecording(ctx context.Context, recordingID string, language string) ([]models.Subtitle, error) {
	sql := `
		SELECT id, recording_id, subtitle_id, language, start_time, end_time,
		       text, confidence, speaker, created_at, updated_at
		FROM subtitles
		WHERE recording_id = $1
	`

	args := []interface{}{recordingID}
	argIdx := 2

	if language != "" {
		sql += " AND language = $" + strconv.Itoa(argIdx)
		args = append(args, language)
		argIdx++
	}

	sql += " ORDER BY start_time ASC"

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subtitles []models.Subtitle
	for rows.Next() {
		var subtitle models.Subtitle
		err := rows.Scan(
			&subtitle.ID,
			&subtitle.RecordingID,
			&subtitle.SubtitleID,
			&subtitle.Language,
			&subtitle.StartTime,
			&subtitle.EndTime,
			&subtitle.Text,
			&subtitle.Confidence,
			&subtitle.Speaker,
			&subtitle.CreatedAt,
			&subtitle.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		subtitles = append(subtitles, subtitle)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return subtitles, nil
}

// DeleteSubtitlesByRecording 删除录制的所有字幕
func (r *Repository) DeleteSubtitlesByRecording(ctx context.Context, recordingID string) error {
	sql := `DELETE FROM subtitles WHERE recording_id = $1`
	_, err := db.Exec(ctx, sql, recordingID)
	return err
}

// ========== 摘要相关 ==========

// CreateSummary 创建摘要
func (r *Repository) CreateSummary(ctx context.Context, summary *models.Summary) error {
	sql := `
		INSERT INTO summaries (
			recording_id, summary_id, summary_type, content, key_points,
			model, tokens_used, language, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		) RETURNING id
	`

	var id int64
	err := db.QueryRow(ctx, sql,
		summary.RecordingID,
		summary.SummaryID,
		summary.SummaryType,
		summary.Content,
		summary.KeyPoints,
		summary.Model,
		summary.TokensUsed,
		summary.Language,
		summary.CreatedAt,
		summary.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	summary.ID = id
	return nil
}

// GetSummariesByRecording 获取录制的所有摘要
func (r *Repository) GetSummariesByRecording(ctx context.Context, recordingID string, summaryType string) ([]models.Summary, error) {
	sql := `
		SELECT id, recording_id, summary_id, summary_type, content, key_points,
		       model, tokens_used, language, created_at, updated_at
		FROM summaries
		WHERE recording_id = $1
	`

	args := []interface{}{recordingID}
	argIdx := 2

	if summaryType != "" {
		sql += " AND summary_type = $" + strconv.Itoa(argIdx)
		args = append(args, summaryType)
		argIdx++
	}

	sql += " ORDER BY created_at DESC"

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var summaries []models.Summary
	for rows.Next() {
		var summary models.Summary
		err := rows.Scan(
			&summary.ID,
			&summary.RecordingID,
			&summary.SummaryID,
			&summary.SummaryType,
			&summary.Content,
			&summary.KeyPoints,
			&summary.Model,
			&summary.TokensUsed,
			&summary.Language,
			&summary.CreatedAt,
			&summary.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, summary)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return summaries, nil
}

// DeleteSummariesByRecording 删除录制的所有摘要
func (r *Repository) DeleteSummariesByRecording(ctx context.Context, recordingID string) error {
	sql := `DELETE FROM summaries WHERE recording_id = $1`
	_, err := db.Exec(ctx, sql, recordingID)
	return err
}

// ========== 新增方法 ==========

// BeginTx 开始事务
func (r *Repository) BeginTx(ctx context.Context) (pgx.Tx, error) {
	return db.Begin(ctx)
}

// GetTaskByRecordingAndType 根据录制ID和类型获取任务
func (r *Repository) GetTaskByRecordingAndType(ctx context.Context, recordingID string, taskType string) (*models.AITask, error) {
	sql := `
		SELECT id, task_id, recording_id, task_type, status, progress,
		       progress_message, error_message, result, created_at, updated_at,
		       started_at, completed_at
		FROM ai_tasks
		WHERE recording_id = $1 AND task_type = $2
		ORDER BY created_at DESC
		LIMIT 1
	`

	var task models.AITask
	err := db.QueryRow(ctx, sql, recordingID, taskType).Scan(
		&task.ID,
		&task.TaskID,
		&task.RecordingID,
		&task.TaskType,
		&task.Status,
		&task.Progress,
		&task.ProgressMessage,
		&task.ErrorMessage,
		&task.Result,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.StartedAt,
		&task.CompletedAt,
	)

	if err != nil {
		return nil, err
	}

	return &task, nil
}

// CreateTask 创建AI任务（别名兼容）
func (r *Repository) CreateTask(ctx context.Context, task *models.AITask) error {
	return r.CreateAITask(ctx, task)
}

// CreateTaskTx 在事务中创建AI任务
func (r *Repository) CreateTaskTx(ctx context.Context, tx pgx.Tx, task *models.AITask) error {
	sql := `
		INSERT INTO ai_tasks (
			task_id, recording_id, task_type, status, progress,
			progress_message, error_message, result, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		) RETURNING id
	`

	var id int64
	err := tx.QueryRow(ctx, sql,
		task.TaskID,
		task.RecordingID,
		task.TaskType,
		task.Status,
		task.Progress,
		task.ProgressMessage,
		task.ErrorMessage,
		task.Result,
		task.CreatedAt,
		task.UpdatedAt,
	).Scan(&id)

	if err != nil {
		return err
	}

	task.ID = id
	return nil
}

// UpdateTaskStatus 更新任务状态（完整版本）
func (r *Repository) UpdateTaskStatus(ctx context.Context, taskID string, status string, progress int, message string, result json.RawMessage, errMsg *string) error {
	now := time.Now()
	sql := `
		UPDATE ai_tasks
		SET status = $1, progress = $2, progress_message = $3, updated_at = $4
	`

	args := []interface{}{status, progress, message, now}
	argIdx := 5

	if status == models.AITaskStatusProcessing {
		sql += ", started_at = $" + strconv.Itoa(argIdx)
		args = append(args, &now)
		argIdx++
	}

	if status == models.AITaskStatusCompleted || status == models.AITaskStatusFailed {
		sql += ", completed_at = $" + strconv.Itoa(argIdx)
		args = append(args, &now)
		argIdx++
	}

	if result != nil {
		sql += ", result = $" + strconv.Itoa(argIdx)
		args = append(args, result)
		argIdx++
	}

	if errMsg != nil {
		sql += ", error_message = $" + strconv.Itoa(argIdx)
		args = append(args, *errMsg)
		argIdx++
	}

	sql += " WHERE task_id = $" + strconv.Itoa(argIdx)
	args = append(args, taskID)

	_, err := db.Exec(ctx, sql, args...)
	return err
}

// UpdateTaskProgress 更新任务进度
func (r *Repository) UpdateTaskProgress(ctx context.Context, taskID string, progress int, message string) error {
	sql := `
		UPDATE ai_tasks
		SET progress = $1, progress_message = $2, updated_at = $3
		WHERE task_id = $4
	`

	_, err := db.Exec(ctx, sql, progress, message, time.Now(), taskID)
	return err
}

// UpdateChapter 更新章节
func (r *Repository) UpdateChapter(ctx context.Context, chapterID string, title, description string) error {
	sql := `
		UPDATE chapters
		SET title = $1, description = $2, updated_at = $3
		WHERE chapter_id = $4
	`

	result, err := db.Exec(ctx, sql, title, description, time.Now(), chapterID)
	if err != nil {
		return err
	}

	if result == 0 {
		return fmt.Errorf("chapter not found: %s", chapterID)
	}

	return nil
}

// DeleteChapter 删除章节
func (r *Repository) DeleteChapter(ctx context.Context, chapterID string) error {
	sql := `DELETE FROM chapters WHERE chapter_id = $1`

	result, err := db.Exec(ctx, sql, chapterID)
	if err != nil {
		return err
	}

	if result == 0 {
		return fmt.Errorf("chapter not found: %s", chapterID)
	}

	return nil
}

// SearchSubtitles 搜索字幕（使用PostgreSQL GIN索引）
func (r *Repository) SearchSubtitles(ctx context.Context, recordingID string, query string) ([]models.Subtitle, error) {
	sql := `
		SELECT id, recording_id, subtitle_id, language, start_time, end_time,
		       text, confidence, speaker, created_at, updated_at
		FROM subtitles
		WHERE recording_id = $1
		  AND to_tsvector('chinese', text) @@ plainto_tsquery('chinese', $2)
		ORDER BY start_time ASC
	`

	rows, err := db.Query(ctx, sql, recordingID, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subtitles []models.Subtitle
	for rows.Next() {
		var subtitle models.Subtitle
		err := rows.Scan(
			&subtitle.ID,
			&subtitle.RecordingID,
			&subtitle.SubtitleID,
			&subtitle.Language,
			&subtitle.StartTime,
			&subtitle.EndTime,
			&subtitle.Text,
			&subtitle.Confidence,
			&subtitle.Speaker,
			&subtitle.CreatedAt,
			&subtitle.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		subtitles = append(subtitles, subtitle)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return subtitles, nil
}

// GetSummaryByRecordingID 获取录制的摘要
func (r *Repository) GetSummaryByRecordingID(ctx context.Context, recordingID string, summaryType string) (*models.Summary, error) {
	summaries, err := r.GetSummariesByRecording(ctx, recordingID, summaryType)
	if err != nil {
		return nil, err
	}

	if len(summaries) == 0 {
		return nil, nil
	}

	return &summaries[0], nil
}

// GetRecordingByID 根据ID获取录制信息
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

// scanAITasks 扫描AI任务行（兼容方法）
func (r *Repository) scanAITasks(rows pgx.Rows) ([]models.AITask, error) {
	var tasks []models.AITask

	for rows.Next() {
		var task models.AITask
		err := rows.Scan(
			&task.ID,
			&task.TaskID,
			&task.RecordingID,
			&task.TaskType,
			&task.Status,
			&task.Progress,
			&task.ProgressMessage,
			&task.ErrorMessage,
			&task.Result,
			&task.CreatedAt,
			&task.UpdatedAt,
			&task.StartedAt,
			&task.CompletedAt,
		)
		if err != nil {
			logger.Error("扫描AI任务行失败", zap.Error(err))
			return nil, err
		}
		tasks = append(tasks, task)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tasks, nil
}
