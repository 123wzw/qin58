package models

import (
	"encoding/json"
	"time"
)

// Room 直播房间
type Room struct {
	ID          int64      `json:"id" db:"id"`
	RoomID      string       `json:"room_id" db:"room_id"`
	Title       string       `json:"title" db:"title"`
	Description string       `json:"description" db:"description"`
	OwnerID     string       `json:"owner_id" db:"owner_id"`
	OwnerName   string       `json:"owner_name" db:"owner_name"`
	Status      string       `json:"status" db:"status"`
	CoverURL    string       `json:"cover_url" db:"cover_url"`
	MaxViewers  int          `json:"max_viewers" db:"max_viewers"`
	IsRecorded  bool         `json:"is_recorded" db:"is_recorded"`
	CreatedAt   time.Time    `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at" db:"updated_at"`
	StartedAt   *time.Time   `json:"started_at" db:"started_at"`
	EndedAt     *time.Time   `json:"ended_at" db:"ended_at"`
}

// RoomStatus 房间状态
const (
	RoomStatusIdle   = "idle"
	RoomStatusLive  = "live"
	RoomStatusEnded = "ended"
)

// StreamSession 直播流会话
type StreamSession struct {
	ID            int64      `json:"id" db:"id"`
	RoomID        string     `json:"room_id" db:"room_id"`
	SessionID     string     `json:"session_id" db:"session_id"`
	StreamKey     string     `json:"stream_key" db:"stream_key"`
	Status        string     `json:"status" db:"status"`
	Resolution    string     `json:"resolution" db:"resolution"`
	VideoCodec    string     `json:"video_codec" db:"video_codec"`
	AudioCodec    string     `json:"audio_codec" db:"audio_codec"`
	Bitrate       int64      `json:"bitrate" db:"bitrate"`
	FPS           int        `json:"fps" db:"fps"`
	Duration      int        `json:"duration" db:"duration"`
	ViewerCount   int        `json:"viewer_count" db:"viewer_count"`
	PeakViewers   int        `json:"peak_viewers" db:"peak_viewers"`
	SDPOffer      string     `json:"-" db:"sdp_offer"`
	SDPAnswer     string     `json:"-" db:"sdp_answer"`
	CreatedAt     time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at" db:"updated_at"`
	StartedAt     *time.Time `json:"started_at" db:"started_at"`
	EndedAt       *time.Time `json:"ended_at" db:"ended_at"`
}

// StreamSessionStatus 流会话状态
const (
	StreamSessionStatusWaiting = "waiting"
	StreamSessionStatusActive  = "active"
	StreamSessionStatusEnded   = "ended"
)

// ViewSession 观看记录
type ViewSession struct {
	ID             int64      `json:"id" db:"id"`
	RoomID         string     `json:"room_id" db:"room_id"`
	SessionID      string     `json:"session_id" db:"session_id"`
	ViewerID       string     `json:"viewer_id" db:"viewer_id"`
	ViewerName     string     `json:"viewer_name" db:"viewer_name"`
	ViewerIP       string     `json:"viewer_ip" db:"viewer_ip"`
	Protocol       string     `json:"protocol" db:"protocol"`
	InitialQuality string     `json:"initial_quality" db:"initial_quality"`
	CurrentQuality string     `json:"current_quality" db:"current_quality"`
	WatchDuration  int        `json:"watch_duration" db:"watch_duration"`
	UserAgent      string     `json:"user_agent" db:"user_agent"`
	JoinedAt       time.Time  `json:"joined_at" db:"joined_at"`
	LeftAt         *time.Time `json:"left_at" db:"left_at"`
}

// ViewProtocol 观看协议
const (
	ProtocolHLS  = "hls"
	ProtocolDASH = "dash"
	ProtocolFLV  = "flv"
)

// Recording 录制文件
type Recording struct {
	ID           int64      `json:"id" db:"id"`
	RoomID       string     `json:"room_id" db:"room_id"`
	SessionID    string     `json:"session_id" db:"session_id"`
	RecordingID  string     `json:"recording_id" db:"recording_id"`
	Title        string     `json:"title" db:"title"`
	FilePath     string     `json:"file_path" db:"file_path"`
	FileName     string     `json:"file_name" db:"file_name"`
	FileSize     int64      `json:"file_size" db:"file_size"`
	Duration     int        `json:"duration" db:"duration"`
	Resolution   string     `json:"resolution" db:"resolution"`
	Format       string     `json:"format" db:"format"`
	StorageType  string     `json:"storage_type" db:"storage_type"`
	ObjectKey    string     `json:"object_key" db:"object_key"`
	BucketName   string     `json:"bucket_name" db:"bucket_name"`
	DownloadURL  string     `json:"download_url" db:"download_url"`
	PreviewURL   string     `json:"preview_url" db:"preview_url"`
	Status       string     `json:"status" db:"status"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at" db:"updated_at"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty" db:"deleted_at"`
}

// RecordingStatus 录制状态
const (
	RecordingStatusRecording  = "recording"
	RecordingStatusProcessing = "processing"
	RecordingStatusReady      = "ready"
	RecordingStatusFailed     = "failed"
)

// StorageType 存储类型
const (
	StorageTypeLocal = "local"
	StorageTypeMinIO = "minio"
)

// DailyStats 观看统计（按天聚合）
type DailyStats struct {
	ID              int64     `json:"id" db:"id"`
	RoomID          string    `json:"room_id" db:"room_id"`
	Date            time.Time `json:"date" db:"date"`
	TotalViewers    int       `json:"total_viewers" db:"total_viewers"`
	TotalViewDuration int64    `json:"total_view_duration" db:"total_view_duration"`
	PeakViewers     int       `json:"peak_viewers" db:"peak_viewers"`
	LiveCount       int       `json:"live_count" db:"live_count"`
	CreatedAt       time.Time `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time `json:"updated_at" db:"updated_at"`
}

// QualitySwitchLog 码率切换日志
type QualitySwitchLog struct {
	ID              int64     `json:"id" db:"id"`
	ViewSessionID   *int64   `json:"view_session_id" db:"view_session_id"`
	ViewerID        string    `json:"viewer_id" db:"viewer_id"`
	RoomID          string    `json:"room_id" db:"room_id"`
	FromQuality     string    `json:"from_quality" db:"from_quality"`
	ToQuality       string    `json:"to_quality" db:"to_quality"`
	Reason          string    `json:"reason" db:"reason"`
	BandwidthBps    int64     `json:"bandwidth_bps" db:"bandwidth_bps"`
	BufferLevel     float64   `json:"buffer_level" db:"buffer_level"`
	CreatedAt       time.Time `json:"created_at" db:"created_at"`
}

// AITask AI任务队列
type AITask struct {
	ID              int64           `json:"id" db:"id"`
	TaskID          string          `json:"task_id" db:"task_id"`
	RecordingID     string          `json:"recording_id" db:"recording_id"`
	TaskType        string          `json:"task_type" db:"task_type"`
	Status          string          `json:"status" db:"status"`
	Progress        int             `json:"progress" db:"progress"`
	ProgressMessage string          `json:"progress_message" db:"progress_message"`
	ErrorMessage    string          `json:"error_message,omitempty" db:"error_message"`
	Result          json.RawMessage `json:"result,omitempty" db:"result"`
	CreatedAt       time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at" db:"updated_at"`
	StartedAt       *time.Time      `json:"started_at,omitempty" db:"started_at"`
	CompletedAt     *time.Time      `json:"completed_at,omitempty" db:"completed_at"`
}

const (
	AITaskTypeChapterDetection = "chapter_detection"
	AITaskTypeTranscription    = "transcription"
	AITaskTypeSummarization    = "summarization"

	AITaskStatusPending    = "pending"
	AITaskStatusProcessing = "processing"
	AITaskStatusCompleted  = "completed"
	AITaskStatusFailed     = "failed"
)

// Chapter 章节
type Chapter struct {
	ID             int64      `json:"id" db:"id"`
	RecordingID    string     `json:"recording_id" db:"recording_id"`
	ChapterID      string     `json:"chapter_id" db:"chapter_id"`
	Title          string     `json:"title" db:"title"`
	Description    string     `json:"description,omitempty" db:"description"`
	StartTime      int        `json:"start_time" db:"start_time"`
	EndTime        *int       `json:"end_time,omitempty" db:"end_time"`
	ThumbnailURL   string     `json:"thumbnail_url,omitempty" db:"thumbnail_url"`
	SlideImageURL  string     `json:"slide_image_url,omitempty" db:"slide_image_url"`
	FrameScore     float64    `json:"frame_score,omitempty" db:"frame_score"`
	Position       int        `json:"position" db:"position"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at" db:"updated_at"`
}

// Subtitle 字幕
type Subtitle struct {
	ID          int64     `json:"id" db:"id"`
	RecordingID string    `json:"recording_id" db:"recording_id"`
	SubtitleID  string    `json:"subtitle_id" db:"subtitle_id"`
	Language    string    `json:"language" db:"language"`
	StartTime   int       `json:"start_time" db:"start_time"`
	EndTime     int       `json:"end_time" db:"end_time"`
	Text        string    `json:"text" db:"text"`
	Confidence  float64   `json:"confidence" db:"confidence"`
	Speaker     string    `json:"speaker,omitempty" db:"speaker"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time `json:"updated_at" db:"updated_at"`
}

// KeyPoint 关键知识点
type KeyPoint struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	StartTime   int    `json:"start_time"`
	EndTime     int    `json:"end_time,omitempty"`
}

// Summary 摘要
type Summary struct {
	ID          int64           `json:"id" db:"id"`
	RecordingID string          `json:"recording_id" db:"recording_id"`
	SummaryID   string          `json:"summary_id" db:"summary_id"`
	SummaryType string          `json:"summary_type" db:"summary_type"`
	Content     string          `json:"content" db:"content"`
	KeyPoints   json.RawMessage `json:"key_points,omitempty" db:"key_points"`
	Model       string          `json:"model,omitempty" db:"model"`
	TokensUsed  int             `json:"tokens_used,omitempty" db:"tokens_used"`
	Language    string          `json:"language" db:"language"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at" db:"updated_at"`
}

const (
	SummaryTypeFull     = "full"
	SummaryTypeBrief    = "brief"
	SummaryTypeKeyPoints = "key_points"
)
