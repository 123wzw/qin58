package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// AITask AI任务
type AITask struct {
	ID          string
	RecordingID string
	TaskType    string
}

// TaskQueue 任务队列管理器
type TaskQueue struct {
	config          *config.AIConfig
	taskQueue       chan AITask
	workerCount     int
	mu              sync.Mutex
	quit            chan struct{}
	wg              sync.WaitGroup
	repository      *Repository
	progressMgr     *ProgressManager
	chapterDetector *ChapterDetector
	transcriber     *WhisperTranscriber
	summarizer      *LLMSummarizer
}

// NewTaskQueue 创建新的任务队列
func NewTaskQueue(cfg *config.AIConfig, repo *Repository, progressMgr *ProgressManager, detectors ...interface{}) *TaskQueue {
	var chapterDetector *ChapterDetector
	var transcriber *WhisperTranscriber
	var summarizer *LLMSummarizer

	for _, d := range detectors {
		switch v := d.(type) {
		case *ChapterDetector:
			chapterDetector = v
		case *WhisperTranscriber:
			transcriber = v
		case *LLMSummarizer:
			summarizer = v
		}
	}

	return &TaskQueue{
		config:          cfg,
		taskQueue:       make(chan AITask, cfg.TaskQueueSize),
		workerCount:     cfg.MaxConcurrentTasks,
		quit:            make(chan struct{}),
		repository:      repo,
		progressMgr:     progressMgr,
		chapterDetector: chapterDetector,
		transcriber:     transcriber,
		summarizer:      summarizer,
	}
}

// Start 启动工作协程
func (q *TaskQueue) Start() {
	q.mu.Lock()
	defer q.mu.Unlock()

	for i := 0; i < q.workerCount; i++ {
		q.wg.Add(1)
		go q.worker(i)
	}

	logger.Info("AI任务队列已启动",
		zap.Int("worker_count", q.workerCount),
		zap.Int("queue_size", q.config.TaskQueueSize),
	)
}

// Stop 优雅关闭
func (q *TaskQueue) Stop() {
	close(q.quit)
	q.wg.Wait()

	close(q.taskQueue)

	logger.Info("AI任务队列已停止")
}

// SubmitTask 提交单个任务
func (q *TaskQueue) SubmitTask(recordingID string, taskType string) (*models.AITask, error) {
	ctx := context.Background()

	existing, err := q.repository.GetTaskByRecordingAndType(ctx, recordingID, taskType)
	if err == nil && existing != nil {
		if existing.Status == models.AITaskStatusPending || existing.Status == models.AITaskStatusProcessing {
			return existing, fmt.Errorf("task already exists: %s", taskType)
		}
	}

	taskID := uuid.New().String()
	now := time.Now()

	task := &models.AITask{
		TaskID:          taskID,
		RecordingID:     recordingID,
		TaskType:        taskType,
		Status:          models.AITaskStatusPending,
		Progress:        0,
		ProgressMessage: "等待处理",
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := q.repository.CreateTask(ctx, task); err != nil {
		return nil, fmt.Errorf("create task failed: %w", err)
	}

	q.taskQueue <- AITask{
		ID:          taskID,
		RecordingID: recordingID,
		TaskType:    taskType,
	}

	logger.Info("AI任务已提交",
		zap.String("task_id", taskID),
		zap.String("recording_id", recordingID),
		zap.String("task_type", taskType),
	)

	return task, nil
}

// SubmitAllTasks 按顺序提交所有任务：章节检测→转录→摘要
func (q *TaskQueue) SubmitAllTasks(recordingID string) ([]*models.AITask, error) {
	ctx := context.Background()

	tx, err := q.repository.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction failed: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	now := time.Now()
	tasks := make([]*models.AITask, 0, 3)
	taskTypes := []string{
		models.AITaskTypeChapterDetection,
		models.AITaskTypeTranscription,
		models.AITaskTypeSummarization,
	}

	for _, taskType := range taskTypes {
		existing, _ := q.repository.GetTaskByRecordingAndType(ctx, recordingID, taskType)
		if existing != nil && (existing.Status == models.AITaskStatusPending || existing.Status == models.AITaskStatusProcessing) {
			tasks = append(tasks, existing)
			continue
		}

		taskID := uuid.New().String()
		task := &models.AITask{
			TaskID:          taskID,
			RecordingID:     recordingID,
			TaskType:        taskType,
			Status:          models.AITaskStatusPending,
			Progress:        0,
			ProgressMessage: "等待处理",
			CreatedAt:       now,
			UpdatedAt:       now,
		}

		if err := q.repository.CreateTaskTx(ctx, tx, task); err != nil {
			return nil, fmt.Errorf("create task %s failed: %w", taskType, err)
		}

		tasks = append(tasks, task)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit transaction failed: %w", err)
	}

	for _, task := range tasks {
		if task.Status == models.AITaskStatusPending {
			q.taskQueue <- AITask{
				ID:          task.TaskID,
				RecordingID: recordingID,
				TaskType:    task.TaskType,
			}
		}
	}

	logger.Info("AI任务组已提交",
		zap.String("recording_id", recordingID),
		zap.Int("task_count", len(tasks)),
	)

	return tasks, nil
}

// worker 工作协程处理循环
func (q *TaskQueue) worker(id int) {
	defer q.wg.Done()

	logger.Debug("AI工作协程已启动", zap.Int("worker_id", id))

	for {
		select {
		case <-q.quit:
			logger.Debug("AI工作协程正在退出", zap.Int("worker_id", id))
			return
		case task, ok := <-q.taskQueue:
			if !ok {
				return
			}
			q.processTask(task)
		}
	}
}

// processTask 处理单个任务
func (q *TaskQueue) processTask(task AITask) {
	ctx := context.Background()
	taskID := task.ID
	recordingID := task.RecordingID
	taskType := task.TaskType

	logger.Info("开始处理AI任务",
		zap.String("task_id", taskID),
		zap.String("recording_id", recordingID),
		zap.String("task_type", taskType),
	)

	if err := q.repository.UpdateTaskStatus(ctx, taskID, models.AITaskStatusProcessing, 5, "开始处理", nil, nil); err != nil {
		logger.Error("更新任务状态失败",
			zap.Error(err),
			zap.String("task_id", taskID),
		)
		return
	}

	progressCh := make(chan ProgressEvent, 10)
	go q.trackProgress(taskID, progressCh)

	var err error
	var result json.RawMessage

	switch taskType {
	case models.AITaskTypeChapterDetection:
		result, err = q.processChapterDetection(ctx, taskID, recordingID, progressCh)
	case models.AITaskTypeTranscription:
		result, err = q.processTranscription(ctx, taskID, recordingID, progressCh)
	case models.AITaskTypeSummarization:
		result, err = q.processSummarization(ctx, taskID, recordingID, progressCh)
	default:
		err = fmt.Errorf("unknown task type: %s", taskType)
	}

	close(progressCh)

	if err != nil {
		logger.Error("AI任务处理失败",
			zap.Error(err),
			zap.String("task_id", taskID),
			zap.String("task_type", taskType),
		)
		errMsg := err.Error()
		_ = q.repository.UpdateTaskStatus(ctx, taskID, models.AITaskStatusFailed, 0, errMsg, nil, &errMsg)
		q.progressMgr.Publish(taskID, ProgressEvent{
			TaskID:   taskID,
			Progress: 0,
			Message:  errMsg,
			Status:   models.AITaskStatusFailed,
		})
		return
	}

	if err := q.repository.UpdateTaskStatus(ctx, taskID, models.AITaskStatusCompleted, 100, "处理完成", result, nil); err != nil {
		logger.Error("更新任务完成状态失败",
			zap.Error(err),
			zap.String("task_id", taskID),
		)
	}

	q.progressMgr.Publish(taskID, ProgressEvent{
		TaskID:   taskID,
		Progress: 100,
		Message:  "处理完成",
		Status:   models.AITaskStatusCompleted,
	})

	logger.Info("AI任务处理完成",
		zap.String("task_id", taskID),
		zap.String("task_type", taskType),
		zap.String("recording_id", recordingID),
	)
}

// processChapterDetection 处理章节检测任务
func (q *TaskQueue) processChapterDetection(ctx context.Context, taskID, recordingID string, progressCh chan<- ProgressEvent) (json.RawMessage, error) {
	if q.chapterDetector == nil {
		return nil, fmt.Errorf("chapter detector not initialized")
	}

	recording, err := q.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		return nil, fmt.Errorf("get recording failed: %w", err)
	}

	if _, err := os.Stat(recording.FilePath); os.IsNotExist(err) {
		return nil, fmt.Errorf("video file not found: %s", recording.FilePath)
	}

	floatProgressCh := make(chan float64, 10)
	go q.adaptProgress(taskID, floatProgressCh, progressCh)

	chapters, err := q.chapterDetector.DetectChapters(recording.FilePath, floatProgressCh, recordingID)
	if err != nil {
		return nil, fmt.Errorf("chapter detection failed: %w", err)
	}

	if err := q.saveChapters(ctx, recordingID, chapters); err != nil {
		logger.Warn("保存章节到数据库失败", zap.Error(err))
	}

	result, _ := json.Marshal(chapters)
	return result, nil
}

// processTranscription 处理语音识别任务
func (q *TaskQueue) processTranscription(ctx context.Context, taskID, recordingID string, progressCh chan<- ProgressEvent) (json.RawMessage, error) {
	if q.transcriber == nil {
		return nil, fmt.Errorf("transcriber not initialized")
	}

	recording, err := q.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		return nil, fmt.Errorf("get recording failed: %w", err)
	}

	if _, err := os.Stat(recording.FilePath); os.IsNotExist(err) {
		return nil, fmt.Errorf("video file not found: %s", recording.FilePath)
	}

	floatProgressCh := make(chan float64, 10)
	go q.adaptProgress(taskID, floatProgressCh, progressCh)

	subtitles, err := q.transcriber.Transcribe(recording.FilePath, floatProgressCh)
	if err != nil {
		return nil, fmt.Errorf("transcription failed: %w", err)
	}

	if err := q.saveSubtitles(ctx, recordingID, subtitles); err != nil {
		logger.Warn("保存字幕到数据库失败", zap.Error(err))
	}

	result, _ := json.Marshal(subtitles)
	return result, nil
}

// processSummarization 处理摘要生成任务
func (q *TaskQueue) processSummarization(ctx context.Context, taskID, recordingID string, progressCh chan<- ProgressEvent) (json.RawMessage, error) {
	if q.summarizer == nil {
		return nil, fmt.Errorf("summarizer not initialized")
	}

	progressCh <- ProgressEvent{
		TaskID:   taskID,
		Progress: 5,
		Message:  "加载字幕数据",
		Status:   models.AITaskStatusProcessing,
	}

	subtitleModels, err := q.repository.GetSubtitlesByRecording(ctx, recordingID, "")
	if err != nil {
		return nil, fmt.Errorf("get subtitles failed: %w", err)
	}

	if len(subtitleModels) == 0 {
		return nil, fmt.Errorf("no subtitles found, please run transcription first")
	}

	subtitles := make([]SubtitleResult, len(subtitleModels))
	for i, sub := range subtitleModels {
		subtitles[i] = SubtitleResult{
			SubtitleID: sub.SubtitleID,
			StartTime:  sub.StartTime,
			EndTime:    sub.EndTime,
			Text:       sub.Text,
			Confidence: sub.Confidence,
		}
	}

	floatProgressCh := make(chan float64, 10)
	go q.adaptProgress(taskID, floatProgressCh, progressCh)

	summaryResult, err := q.summarizer.Summarize(subtitles, floatProgressCh)
	if err != nil {
		return nil, fmt.Errorf("summarization failed: %w", err)
	}

	if err := q.saveSummary(ctx, recordingID, summaryResult); err != nil {
		logger.Warn("保存摘要到数据库失败", zap.Error(err))
	}

	result, _ := json.Marshal(summaryResult)
	return result, nil
}

// adaptProgress 适配 float64 进度到 ProgressEvent
func (q *TaskQueue) adaptProgress(taskID string, floatCh <-chan float64, eventCh chan<- ProgressEvent) {
	for p := range floatCh {
		progress := int(p)
		if progress < 5 {
			progress = 5
		}
		if progress > 95 {
			progress = 95
		}
		eventCh <- ProgressEvent{
			TaskID:   taskID,
			Progress: progress,
			Message:  fmt.Sprintf("处理中 %d%%", progress),
			Status:   models.AITaskStatusProcessing,
		}
	}
}

// trackProgress 跟踪并推送进度
func (q *TaskQueue) trackProgress(taskID string, progressCh <-chan ProgressEvent) {
	for event := range progressCh {
		event.TaskID = taskID

		if err := q.repository.UpdateTaskProgress(context.Background(), taskID, event.Progress, event.Message); err != nil {
			logger.Debug("更新任务进度失败",
				zap.Error(err),
				zap.String("task_id", taskID),
			)
		}

		q.progressMgr.Publish(taskID, event)

		logger.Debug("AI任务进度",
			zap.String("task_id", taskID),
			zap.Int("progress", event.Progress),
			zap.String("message", event.Message),
		)
	}
}

// saveChapters 保存章节到数据库
func (q *TaskQueue) saveChapters(ctx context.Context, recordingID string, chapters []ChapterResult) error {
	if len(chapters) == 0 {
		return nil
	}

	if err := q.repository.DeleteChaptersByRecording(ctx, recordingID); err != nil {
		logger.Warn("删除旧章节失败", zap.Error(err))
	}

	chapterModels := make([]models.Chapter, len(chapters))
	now := time.Now()

	for i, ch := range chapters {
		chapterModels[i] = models.Chapter{
			RecordingID:   recordingID,
			ChapterID:     ch.ChapterID,
			Title:         ch.Title,
			StartTime:     ch.StartTime,
			EndTime:       &ch.EndTime,
			ThumbnailURL:  ch.ThumbnailURL,
			SlideImageURL: ch.SlideImageURL,
			FrameScore:    ch.FrameScore,
			Position:      i,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
	}

	return q.repository.CreateChapters(ctx, chapterModels)
}

// saveSubtitles 保存字幕到数据库
func (q *TaskQueue) saveSubtitles(ctx context.Context, recordingID string, subtitles []SubtitleResult) error {
	if len(subtitles) == 0 {
		return nil
	}

	if err := q.repository.DeleteSubtitlesByRecording(ctx, recordingID); err != nil {
		logger.Warn("删除旧字幕失败", zap.Error(err))
	}

	subtitleModels := make([]models.Subtitle, len(subtitles))
	now := time.Now()

	for i, sub := range subtitles {
		subtitleModels[i] = models.Subtitle{
			RecordingID: recordingID,
			SubtitleID:  sub.SubtitleID,
			Language:    "zh",
			StartTime:   sub.StartTime,
			EndTime:     sub.EndTime,
			Text:        sub.Text,
			Confidence:  sub.Confidence,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	}

	return q.repository.CreateSubtitles(ctx, subtitleModels)
}

// saveSummary 保存摘要到数据库
func (q *TaskQueue) saveSummary(ctx context.Context, recordingID string, result *SummaryResult) error {
	if result == nil {
		return nil
	}

	if err := q.repository.DeleteSummariesByRecording(ctx, recordingID); err != nil {
		logger.Warn("删除旧摘要失败", zap.Error(err))
	}

	keyPointsJSON, _ := json.Marshal(result.KeyPoints)
	now := time.Now()

	summary := &models.Summary{
		RecordingID: recordingID,
		SummaryID:   result.SummaryID,
		SummaryType: models.SummaryTypeFull,
		Content:     result.Summary,
		KeyPoints:   keyPointsJSON,
		Model:       result.Model,
		TokensUsed:  result.TokensUsed,
		Language:    "zh",
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	return q.repository.CreateSummary(ctx, summary)
}
