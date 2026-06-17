package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// AIService AI服务整合
type AIService struct {
	config      *config.AIConfig
	taskQueue   *TaskQueue
	sseHandler  *SSEHandler
	repository  *Repository
	progressMgr *ProgressManager
}

// NewAIService 创建AI服务
func NewAIService(cfg *config.AIConfig, repo *Repository, progressMgr *ProgressManager) *AIService {
	taskQueue := NewTaskQueue(cfg, repo, progressMgr)
	sseHandler := NewSSEHandler(progressMgr, cfg)

	return &AIService{
		config:      cfg,
		taskQueue:   taskQueue,
		sseHandler:  sseHandler,
		repository:  repo,
		progressMgr: progressMgr,
	}
}

// SetDetectors 设置检测器
func (s *AIService) SetDetectors(chapterDetector *ChapterDetector, transcriber *WhisperTranscriber, summarizer *LLMSummarizer) {
	s.taskQueue.chapterDetector = chapterDetector
	s.taskQueue.transcriber = transcriber
	s.taskQueue.summarizer = summarizer
}

// Start 启动服务
func (s *AIService) Start() error {
	s.taskQueue.Start()
	logger.Info("AI服务已启动")
	return nil
}

// Stop 停止服务
func (s *AIService) Stop() error {
	s.taskQueue.Stop()
	logger.Info("AI服务已停止")
	return nil
}

// OnRecordingComplete 录制完成回调
func (s *AIService) OnRecordingComplete(recordingID string) {
	if s.config.AutoProcessOnRecordingEnd {
		logger.Info("检测到录制完成，自动启动AI处理",
			zap.String("recording_id", recordingID),
		)
		_, err := s.SubmitAllTasks(recordingID)
		if err != nil {
			logger.Error("自动提交AI任务失败",
				zap.Error(err),
				zap.String("recording_id", recordingID),
			)
		}
	}
}

// SubmitTask 提交单个任务
func (s *AIService) SubmitTask(recordingID string, taskType string) (*models.AITask, error) {
	return s.taskQueue.SubmitTask(recordingID, taskType)
}

// SubmitAllTasks 提交所有任务
func (s *AIService) SubmitAllTasks(recordingID string) ([]*models.AITask, error) {
	return s.taskQueue.SubmitAllTasks(recordingID)
}

// GetTask 获取任务
func (s *AIService) GetTask(ctx context.Context, taskID string) (*models.AITask, error) {
	return s.repository.GetAITaskByTaskID(ctx, taskID)
}

// GetTasksByRecording 获取录制的所有任务
func (s *AIService) GetTasksByRecording(ctx context.Context, recordingID string) ([]models.AITask, error) {
	return s.repository.GetAITasksByRecording(ctx, recordingID)
}

// GetChapters 获取章节
func (s *AIService) GetChapters(ctx context.Context, recordingID string) ([]models.Chapter, error) {
	chapters, err := s.repository.GetChaptersByRecording(ctx, recordingID)
	if err != nil {
		return nil, err
	}

	sort.Slice(chapters, func(i, j int) bool {
		return chapters[i].Position < chapters[j].Position
	})

	return chapters, nil
}

// UpdateChapter 更新章节
func (s *AIService) UpdateChapter(ctx context.Context, chapterID string, title, description string) error {
	return s.repository.UpdateChapter(ctx, chapterID, title, description)
}

// DeleteChapter 删除章节
func (s *AIService) DeleteChapter(ctx context.Context, chapterID string) error {
	return s.repository.DeleteChapter(ctx, chapterID)
}

// GetSubtitles 获取字幕
func (s *AIService) GetSubtitles(ctx context.Context, recordingID string, language string) ([]models.Subtitle, error) {
	subtitles, err := s.repository.GetSubtitlesByRecording(ctx, recordingID, language)
	if err != nil {
		return nil, err
	}

	sort.Slice(subtitles, func(i, j int) bool {
		return subtitles[i].StartTime < subtitles[j].StartTime
	})

	return subtitles, nil
}

// SearchSubtitles 搜索字幕
func (s *AIService) SearchSubtitles(ctx context.Context, recordingID string, query string) ([]models.Subtitle, error) {
	if query == "" {
		return nil, fmt.Errorf("search query is required")
	}

	return s.repository.SearchSubtitles(ctx, recordingID, query)
}

// GetSummary 获取摘要
func (s *AIService) GetSummary(ctx context.Context, recordingID string) (*models.Summary, []models.KeyPoint, error) {
	summary, err := s.repository.GetSummaryByRecordingID(ctx, recordingID, models.SummaryTypeFull)
	if err != nil {
		return nil, nil, err
	}

	if summary == nil {
		return nil, nil, fmt.Errorf("summary not found")
	}

	var keyPoints []models.KeyPoint
	if len(summary.KeyPoints) > 0 {
		if err := json.Unmarshal(summary.KeyPoints, &keyPoints); err != nil {
			logger.Warn("解析关键点失败", zap.Error(err))
		}
	}

	return summary, keyPoints, nil
}

// ExportMarkdown 导出Markdown
func (s *AIService) ExportMarkdown(ctx context.Context, recordingID string) (string, error) {
	recording, err := s.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		return "", fmt.Errorf("get recording failed: %w", err)
	}

	title := recording.Title
	if title == "" {
		title = "未命名直播"
	}

	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("# 直播回放 - %s\n\n", title))

	if !recording.CreatedAt.IsZero() {
		sb.WriteString(fmt.Sprintf("录制时间: %s\n\n", recording.CreatedAt.Format("2006-01-02 15:04:05")))
	}

	summary, keyPoints, err := s.GetSummary(ctx, recordingID)
	if err == nil && summary != nil {
		if summary.Content != "" {
			sb.WriteString("## 内容摘要\n\n")
			sb.WriteString(summary.Content)
			sb.WriteString("\n\n")
		}
	}

	chapters, err := s.GetChapters(ctx, recordingID)
	if err == nil && len(chapters) > 0 {
		sb.WriteString("## 章节导航\n\n")
		for i, ch := range chapters {
			timeStr := formatTime(int(ch.StartTime))
			sb.WriteString(fmt.Sprintf("%d. [%s](?t=%d) (%s)\n",
				i+1, ch.Title, int(ch.StartTime), timeStr))
		}
		sb.WriteString("\n")
	}

	if len(keyPoints) > 0 {
		sb.WriteString("## 关键知识点\n\n")
		for _, kp := range keyPoints {
			startTime := formatTime(int(kp.StartTime))
			endTime := formatTime(int(kp.EndTime))
			sb.WriteString(fmt.Sprintf("### %s (%s - %s)\n\n", kp.Title, startTime, endTime))
			sb.WriteString(kp.Description)
			sb.WriteString("\n\n")
		}
	}

	subtitles, err := s.GetSubtitles(ctx, recordingID, "zh")
	if err == nil && len(subtitles) > 0 {
		sb.WriteString("## 完整字幕\n\n")
		sb.WriteString("| 时间 | 内容 |\n")
		sb.WriteString("|------|------|\n")
		for _, sub := range subtitles {
			timeStr := formatTime(int(sub.StartTime))
			text := strings.ReplaceAll(sub.Text, "|", "\\|")
			sb.WriteString(fmt.Sprintf("| [%s](?t=%d) | %s |\n",
				timeStr, int(sub.StartTime), text))
		}
		sb.WriteString("\n")
	}

	return sb.String(), nil
}

// GetSSEHandler 获取SSE处理器
func (s *AIService) GetSSEHandler() *SSEHandler {
	return s.sseHandler
}

// GetTaskQueue 获取任务队列
func (s *AIService) GetTaskQueue() *TaskQueue {
	return s.taskQueue
}

// GetRepository 获取仓库
func (s *AIService) GetRepository() *Repository {
	return s.repository
}

// GetConfig 获取配置
func (s *AIService) GetConfig() *config.AIConfig {
	return s.config
}

// GetProgressManager 获取进度管理器
func (s *AIService) GetProgressManager() *ProgressManager {
	return s.progressMgr
}
