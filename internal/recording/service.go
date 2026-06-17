package recording

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// RecordingSession 录制会话
type RecordingSession struct {
	mu           sync.RWMutex
	RecordingID  string
	RoomID       string
	SessionID    string
	Title        string
	FilePath     string
	FileName     string
	StartTime    time.Time
	EndTime      *time.Time
	Status       string
	StreamKey    string
	uploadProgress *UploadProgress
}

// RecordingService 录制服务
type RecordingService struct {
	mu                    sync.RWMutex
	config                *Config
	minioClient           *MinIOClient
	repository            *Repository
	sessions              map[string]*RecordingSession
	uploadQueue           chan string
	cleanupStop           chan struct{}
	uploadStop            chan struct{}
	wg                    sync.WaitGroup
	onRecordingUploaded   func(recording *models.Recording)
}

// NewRecordingService 创建新的录制服务
func NewRecordingService(config *Config) (*RecordingService, error) {
	minioClient, err := NewMinIOClient(&config.MinIO)
	if err != nil {
		return nil, fmt.Errorf("create minio client failed: %w", err)
	}

	return &RecordingService{
		config:      config,
		minioClient: minioClient,
		repository:  NewRepository(),
		sessions:    make(map[string]*RecordingSession),
		uploadQueue: make(chan string, 100),
		cleanupStop: make(chan struct{}),
		uploadStop:  make(chan struct{}),
	}, nil
}

// Start 启动录制服务
func (s *RecordingService) Start(ctx context.Context) error {
	if err := s.minioClient.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("ensure minio bucket failed: %w", err)
	}

	if err := os.MkdirAll(s.config.OutputDir, 0755); err != nil {
		return fmt.Errorf("create output dir failed: %w", err)
	}

	s.wg.Add(2)
	go s.uploadWorker()
	go s.cleanupWorker()

	logger.Info("录制服务已启动",
		zap.String("output_dir", s.config.OutputDir),
		zap.String("minio_bucket", s.config.MinIO.Bucket),
		zap.Int("retention_days", s.config.RetentionDays),
	)

	return nil
}

// Stop 停止录制服务
func (s *RecordingService) Stop() {
	close(s.cleanupStop)
	close(s.uploadStop)
	s.wg.Wait()

	s.mu.Lock()
	s.sessions = make(map[string]*RecordingSession)
	s.mu.Unlock()

	logger.Info("录制服务已停止")
}

// StartRecording 开始录制
func (s *RecordingService) StartRecording(ctx context.Context, roomID, sessionID, streamKey, title string) (*models.Recording, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.sessions[roomID]; exists {
		return nil, fmt.Errorf("recording already exists for room %s", roomID)
	}

	recordingID := uuid.New().String()
	timestamp := time.Now().Format("20060102_150405")
	fileName := fmt.Sprintf("%s_%s.mp4", roomID, timestamp)
	filePath := filepath.Join(s.config.OutputDir, roomID, fileName)

	roomDir := filepath.Dir(filePath)
	if err := os.MkdirAll(roomDir, 0755); err != nil {
		return nil, fmt.Errorf("create room dir failed: %w", err)
	}

	now := time.Now()
	recording := &models.Recording{
		RoomID:      roomID,
		SessionID:   sessionID,
		RecordingID: recordingID,
		Title:       title,
		FilePath:    filePath,
		FileName:    fileName,
		Format:      "mp4",
		StorageType: models.StorageTypeLocal,
		Status:      models.RecordingStatusRecording,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.repository.CreateRecording(ctx, recording); err != nil {
		return nil, fmt.Errorf("create recording record failed: %w", err)
	}

	session := &RecordingSession{
		RecordingID: recordingID,
		RoomID:      roomID,
		SessionID:   sessionID,
		Title:       title,
		FilePath:    filePath,
		FileName:    fileName,
		StartTime:   now,
		Status:      models.RecordingStatusRecording,
		StreamKey:   streamKey,
	}

	s.sessions[roomID] = session

	logger.Info("开始录制",
		zap.String("room_id", roomID),
		zap.String("recording_id", recordingID),
		zap.String("file_path", filePath),
	)

	return recording, nil
}

// StopRecording 停止录制
func (s *RecordingService) StopRecording(ctx context.Context, roomID string) (*models.Recording, error) {
	s.mu.Lock()
	session, exists := s.sessions[roomID]
	s.mu.Unlock()

	if !exists {
		return nil, fmt.Errorf("recording not found for room %s", roomID)
	}

	session.mu.Lock()
	now := time.Now()
	session.EndTime = &now
	session.Status = models.RecordingStatusProcessing
	session.mu.Unlock()

	fileInfo, err := os.Stat(session.FilePath)
	var fileSize int64
	if err == nil {
		fileSize = fileInfo.Size()
	}

	duration := int(now.Sub(session.StartTime).Seconds())

	if err := s.repository.UpdateRecordingStatus(ctx, session.RecordingID, models.RecordingStatusProcessing, &fileSize); err != nil {
		logger.Error("更新录制状态失败",
			zap.Error(err),
			zap.String("recording_id", session.RecordingID),
		)
	}

	if err := s.repository.UpdateRecordingDuration(ctx, session.RecordingID, duration); err != nil {
		logger.Error("更新录制时长失败",
			zap.Error(err),
			zap.String("recording_id", session.RecordingID),
		)
	}

	recording, err := s.repository.GetRecordingByID(ctx, session.RecordingID)
	if err != nil {
		return nil, err
	}

	s.uploadQueue <- session.RecordingID

	s.mu.Lock()
	delete(s.sessions, roomID)
	s.mu.Unlock()

	logger.Info("停止录制",
		zap.String("room_id", roomID),
		zap.String("recording_id", session.RecordingID),
		zap.Int64("file_size", fileSize),
		zap.Int("duration", duration),
	)

	return recording, nil
}

// uploadWorker 上传工作协程
func (s *RecordingService) uploadWorker() {
	defer s.wg.Done()

	for {
		select {
		case <-s.uploadStop:
			return
		case recordingID, ok := <-s.uploadQueue:
			if !ok {
				return
			}
			s.processUpload(recordingID)
		}
	}
}

// processUpload 处理上传
func (s *RecordingService) processUpload(recordingID string) {
	ctx := context.Background()

	recording, err := s.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		logger.Error("获取录制记录失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		return
	}

	if _, err := os.Stat(recording.FilePath); os.IsNotExist(err) {
		logger.Error("录制文件不存在",
			zap.String("recording_id", recordingID),
			zap.String("file_path", recording.FilePath),
		)
		_ = s.repository.UpdateRecordingStatus(ctx, recordingID, models.RecordingStatusFailed, nil)
		return
	}

	objectKey := fmt.Sprintf("recordings/%s/%s", recording.RoomID, recording.FileName)

	progressCh := make(chan UploadProgress, 10)
	go s.trackUploadProgress(recordingID, progressCh)

	uploadedSize, err := s.minioClient.UploadFileWithRetry(
		ctx,
		recording.FilePath,
		objectKey,
		"video/mp4",
		s.config.MaxUploadRetry,
		s.config.UploadRetryInterval,
		progressCh,
	)

	close(progressCh)

	if err != nil {
		logger.Error("上传录制文件失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
			zap.String("file_path", recording.FilePath),
		)
		_ = s.repository.UpdateRecordingStatus(ctx, recordingID, models.RecordingStatusFailed, nil)
		return
	}

	downloadURL, err := s.minioClient.GeneratePresignedURL(ctx, objectKey, 7*24*time.Hour)
	if err != nil {
		logger.Error("生成预签名URL失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
	}

	if err := s.repository.UpdateRecordingUploadInfo(
		ctx,
		recordingID,
		objectKey,
		s.minioClient.GetBucketName(),
		downloadURL,
		downloadURL,
	); err != nil {
		logger.Error("更新录制上传信息失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		return
	}

	_ = s.repository.UpdateRecordingStatus(ctx, recordingID, models.RecordingStatusReady, &uploadedSize)

	if s.onRecordingUploaded != nil {
		go s.onRecordingUploaded(recording)
	}

	if s.config.AutoDeleteLocal {
		if err := os.Remove(recording.FilePath); err != nil {
			logger.Error("删除本地录制文件失败",
				zap.Error(err),
				zap.String("file_path", recording.FilePath),
			)
		} else {
			logger.Debug("已删除本地录制文件",
				zap.String("file_path", recording.FilePath),
			)
		}
	}

	logger.Info("录制上传完成",
		zap.String("recording_id", recordingID),
		zap.String("object_key", objectKey),
		zap.Int64("uploaded_size", uploadedSize),
	)
}

// trackUploadProgress 跟踪上传进度
func (s *RecordingService) trackUploadProgress(recordingID string, progressCh <-chan UploadProgress) {
	s.mu.Lock()
	session, exists := s.sessions[recordingID]
	s.mu.Unlock()

	for progress := range progressCh {
		if exists {
			session.mu.Lock()
			session.uploadProgress = &progress
			session.mu.Unlock()
		}

		if progress.Percentage > 0 && int(progress.Percentage)%25 == 0 {
			logger.Debug("上传进度",
				zap.String("recording_id", recordingID),
				zap.Float64("percentage", progress.Percentage),
				zap.Int64("uploaded", progress.UploadedSize),
				zap.Int64("total", progress.TotalSize),
			)
		}
	}
}

// cleanupWorker 清理工作协程
func (s *RecordingService) cleanupWorker() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.CleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.cleanupStop:
			return
		case <-ticker.C:
			s.cleanupExpiredRecordings()
			s.cleanupEmptyDirs()
		}
	}
}

// cleanupExpiredRecordings 清理过期录制
func (s *RecordingService) cleanupExpiredRecordings() {
	ctx := context.Background()

	if s.config.RetentionDays <= 0 {
		return
	}

	recordings, err := s.repository.GetExpiredRecordings(ctx, s.config.RetentionDays)
	if err != nil {
		logger.Error("获取过期录制失败", zap.Error(err))
		return
	}

	for _, recording := range recordings {
		if recording.ObjectKey != "" {
			if err := s.minioClient.DeleteObject(ctx, recording.ObjectKey); err != nil {
				logger.Error("删除MinIO对象失败",
					zap.Error(err),
					zap.String("object_key", recording.ObjectKey),
				)
			}
		}

		if _, err := os.Stat(recording.FilePath); err == nil {
			if err := os.Remove(recording.FilePath); err != nil {
				logger.Error("删除本地文件失败",
					zap.Error(err),
					zap.String("file_path", recording.FilePath),
				)
			}
		}

		if err := s.repository.DeleteRecording(ctx, recording.RecordingID); err != nil {
			logger.Error("删除录制记录失败",
				zap.Error(err),
				zap.String("recording_id", recording.RecordingID),
			)
			continue
		}

		logger.Info("已清理过期录制",
			zap.String("recording_id", recording.RecordingID),
			zap.String("room_id", recording.RoomID),
		)
	}
}

// cleanupEmptyDirs 清理空目录
func (s *RecordingService) cleanupEmptyDirs() {
	entries, err := os.ReadDir(s.config.OutputDir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		dirPath := filepath.Join(s.config.OutputDir, entry.Name())
		subEntries, err := os.ReadDir(dirPath)
		if err != nil {
			continue
		}

		if len(subEntries) == 0 {
			if err := os.Remove(dirPath); err == nil {
				logger.Debug("已清理空目录", zap.String("dir", dirPath))
			}
		}
	}
}

// GetRecording 获取录制信息
func (s *RecordingService) GetRecording(ctx context.Context, recordingID string) (*models.Recording, error) {
	return s.repository.GetRecordingByID(ctx, recordingID)
}

// GetRecordings 获取房间录制列表
func (s *RecordingService) GetRecordings(ctx context.Context, roomID, status string, limit, offset int) ([]models.Recording, int, error) {
	return s.repository.GetRecordingsByRoom(ctx, roomID, status, limit, offset)
}

// GetRecordingSession 获取录制会话
func (s *RecordingService) GetRecordingSession(roomID string) (*RecordingSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	session, exists := s.sessions[roomID]
	return session, exists
}

// ListActiveSessions 列出活跃录制会话
func (s *RecordingService) ListActiveSessions() []*RecordingSession {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sessions := make([]*RecordingSession, 0, len(s.sessions))
	for _, session := range s.sessions {
		sessions = append(sessions, session)
	}
	return sessions
}

// GetUploadProgress 获取上传进度
func (s *RecordingService) GetUploadProgress(recordingID string) (*UploadProgress, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	session, exists := s.sessions[recordingID]
	if !exists {
		return nil, false
	}

	session.mu.RLock()
	defer session.mu.RUnlock()

	if session.uploadProgress == nil {
		return nil, false
	}

	progress := *session.uploadProgress
	return &progress, true
}

// GeneratePlayURL 生成播放URL
func (s *RecordingService) GeneratePlayURL(ctx context.Context, recordingID string, expires time.Duration) (string, error) {
	recording, err := s.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		return "", fmt.Errorf("get recording failed: %w", err)
	}

	if recording.Status != models.RecordingStatusReady {
		return "", fmt.Errorf("recording not ready, status: %s", recording.Status)
	}

	if recording.ObjectKey == "" {
		return "", fmt.Errorf("recording not uploaded")
	}

	return s.minioClient.GeneratePresignedURL(ctx, recording.ObjectKey, expires)
}

// DeleteRecording 删除录制
func (s *RecordingService) DeleteRecording(ctx context.Context, recordingID string) error {
	recording, err := s.repository.GetRecordingByID(ctx, recordingID)
	if err != nil {
		return fmt.Errorf("get recording failed: %w", err)
	}

	if recording.ObjectKey != "" {
		if err := s.minioClient.DeleteObject(ctx, recording.ObjectKey); err != nil {
			logger.Error("删除MinIO对象失败",
				zap.Error(err),
				zap.String("object_key", recording.ObjectKey),
			)
		}
	}

	if _, err := os.Stat(recording.FilePath); err == nil {
		_ = os.Remove(recording.FilePath)
	}

	return s.repository.DeleteRecording(ctx, recordingID)
}

// GetConfig 获取配置
func (s *RecordingService) GetConfig() *Config {
	return s.config
}

// GetMinIOClient 获取MinIO客户端
func (s *RecordingService) GetMinIOClient() *MinIOClient {
	return s.minioClient
}

// SetOnRecordingUploaded 设置录制上传完成回调
func (s *RecordingService) SetOnRecordingUploaded(fn func(recording *models.Recording)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRecordingUploaded = fn
}
