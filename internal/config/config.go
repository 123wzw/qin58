package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

// Config 应用配置结构体
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Database  DatabaseConfig  `yaml:"database"`
	WebRTC    WebRTCConfig    `yaml:"webrtc"`
	Transcode TranscodeConfig `yaml:"transcode"`
	HLS       HLSConfig       `yaml:"hls"`
	DASH      DASHConfig      `yaml:"dash"`
	FLV       FLVConfig       `yaml:"flv"`
	Recording RecordingConfig `yaml:"recording"`
	Storage   StorageConfig   `yaml:"storage"`
	AI        AIConfig        `yaml:"ai"`
	Logging   LoggingConfig   `yaml:"logging"`
}

// AIConfig AI服务配置
type AIConfig struct {
	Enabled                  bool                       `yaml:"enabled"`
	AutoProcessOnRecordingEnd bool                       `yaml:"auto_process_on_recording_end"`
	MaxConcurrentTasks       int                        `yaml:"max_concurrent_tasks"`
	TaskQueueSize            int                        `yaml:"task_queue_size"`
	SSEKeepAliveInterval     int                        `yaml:"sse_keepalive_interval"`
	TempDir                  string                     `yaml:"temp_dir"`
	ChapterDetection         AIChapterDetectionConfig   `yaml:"chapter_detection"`
	Transcription            AITranscriptionConfig      `yaml:"transcription"`
	Summarization            AISummarizationConfig      `yaml:"summarization"`
}

// AIChapterDetectionConfig PPT章节检测配置
type AIChapterDetectionConfig struct {
	Enabled              bool    `yaml:"enabled"`
	FFmpegPath           string  `yaml:"ffmpeg_path"`
	FFprobePath          string  `yaml:"ffprobe_path"`
	FrameInterval        float64 `yaml:"frame_interval"`
	SimilarityThreshold  float64 `yaml:"similarity_threshold"`
	MinChapterInterval   int     `yaml:"min_chapter_interval"`
	ExtractSlideImages   bool    `yaml:"extract_slide_images"`
	SlideImageDir        string  `yaml:"slide_image_dir"`
	ThumbnailDir         string  `yaml:"thumbnail_dir"`
}

// AITranscriptionConfig 语音识别配置
type AITranscriptionConfig struct {
	Enabled         bool   `yaml:"enabled"`
	WhisperAPIURL   string `yaml:"whisper_api_url"`
	WhisperAPIKey   string `yaml:"whisper_api_key"`
	WhisperModel    string `yaml:"whisper_model"`
	Language        string `yaml:"language"`
	ExtractAudio    bool   `yaml:"extract_audio"`
	AudioSampleRate int    `yaml:"audio_sample_rate"`
	ChunkDuration   int    `yaml:"chunk_duration"`
}

// AISummarizationConfig LLM摘要配置
type AISummarizationConfig struct {
	Enabled        bool    `yaml:"enabled"`
	LLMAPIURL      string  `yaml:"llm_api_url"`
	LLMAPIKey      string  `yaml:"llm_api_key"`
	LLMModel       string  `yaml:"llm_model"`
	MaxTokens      int     `yaml:"max_tokens"`
	Temperature    float64 `yaml:"temperature"`
	Language       string  `yaml:"language"`
	PromptTemplate string  `yaml:"prompt_template"`
}

// ServerConfig 服务配置
type ServerConfig struct {
	HTTPPort int    `yaml:"http_port"`
	HTTPSPort int   `yaml:"https_port"`
	Host     string `yaml:"host"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Host        string `yaml:"host"`
	Port        int    `yaml:"port"`
	User        string `yaml:"user"`
	Password    string `yaml:"password"`
	DBName      string `yaml:"dbname"`
	SSLMode     string `yaml:"sslmode"`
	MaxOpenConns int   `yaml:"max_open_conns"`
	MaxIdleConns int   `yaml:"max_idle_conns"`
}

// WebRTCConfig WebRTC配置
type WebRTCConfig struct {
	ICEServers    []ICEServer   `yaml:"ice_servers"`
	TurnServer    TurnServerConfig `yaml:"turn_server"`
	MaxPacketSize int           `yaml:"max_packet_size"`
}

// ICEServer ICE服务器配置
type ICEServer struct {
	URLs string `yaml:"urls"`
}

// TurnServerConfig TURN服务器配置
type TurnServerConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Realm    string `yaml:"realm"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	TCPPort  int    `yaml:"tcp_port"`
}

// TranscodeConfig 转码配置
type TranscodeConfig struct {
	FFmpegPath  string          `yaml:"ffmpeg_path"`
	FFprobePath string          `yaml:"ffprobe_path"`
	Profiles    []TranscodeProfile `yaml:"profiles"`
}

// TranscodeProfile 转码配置项
type TranscodeProfile struct {
	Name         string `yaml:"name"`
	Width        int    `yaml:"width"`
	Height       int    `yaml:"height"`
	VideoBitrate string `yaml:"video_bitrate"`
	AudioBitrate string `yaml:"audio_bitrate"`
	FPS          int    `yaml:"fps"`
	Preset       string `yaml:"preset"`
}

// HLSConfig HLS配置
type HLSConfig struct {
	Enabled         bool    `yaml:"enabled"`
	SegmentDuration float64 `yaml:"segment_duration"`
	PlaylistSize    int     `yaml:"playlist_size"`
	LLHLS           LLHLSConfig `yaml:"ll_hls"`
	OutputDir       string  `yaml:"output_dir"`
}

// LLHLSConfig 低延迟HLS配置
type LLHLSConfig struct {
	Enabled      bool    `yaml:"enabled"`
	PartDuration float64 `yaml:"part_duration"`
	PreloadHint  bool    `yaml:"preload_hint"`
}

// DASHConfig DASH配置
type DASHConfig struct {
	Enabled         bool    `yaml:"enabled"`
	SegmentDuration float64 `yaml:"segment_duration"`
	MinBufferTime   float64 `yaml:"min_buffer_time"`
	OutputDir       string  `yaml:"output_dir"`
}

// FLVConfig FLV配置
type FLVConfig struct {
	Enabled  bool `yaml:"enabled"`
	GOPCache bool `yaml:"gop_cache"`
}

// RecordingConfig 录制配置
type RecordingConfig struct {
	Enabled         bool           `yaml:"enabled"`
	OutputDir       string         `yaml:"output_dir"`
	MinIO           MinIOConfig    `yaml:"minio"`
	AutoDeleteLocal bool           `yaml:"auto_delete_local"`
	RetentionDays   int            `yaml:"retention_days"`
}

// MinIOConfig MinIO配置
type MinIOConfig struct {
	Endpoint  string `yaml:"endpoint"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Bucket    string `yaml:"bucket"`
	UseSSL    bool   `yaml:"use_ssl"`
}

// StorageConfig 存储配置
type StorageConfig struct {
	DataDir string `yaml:"data_dir"`
	TempDir string `yaml:"temp_dir"`
}

// LoggingConfig 日志配置
type LoggingConfig struct {
	Level      string `yaml:"level"`
	File       string `yaml:"file"`
	MaxSize    int    `yaml:"max_size"`
	MaxBackups int    `yaml:"max_backups"`
	MaxAge     int    `yaml:"max_age"`
}

// DSN 返回数据库连接字符串
func (c DatabaseConfig) DSN() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host, c.Port, c.User, c.Password, c.DBName, c.SSLMode)
}

// Load 加载配置
// 优先级: 环境变量 > .env文件 > YAML文件 > 默认值
func Load(configPath string) (*Config, error) {
	cfg := &Config{}

	// 1. 加载YAML配置文件
	if err := loadYAML(configPath, cfg); err != nil {
		return nil, fmt.Errorf("加载YAML配置失败: %w", err)
	}

	// 2. 加载.env文件
	_ = godotenv.Load()

	// 3. 用环境变量覆盖配置
	applyEnvOverrides(cfg)

	return cfg, nil
}

// loadYAML 加载YAML配置文件
func loadYAML(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("解析YAML失败: %w", err)
	}

	return nil
}

// applyEnvOverrides 用环境变量覆盖配置
func applyEnvOverrides(cfg *Config) {
	// Server
	if v := os.Getenv("SERVER_HTTP_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.Server.HTTPPort = p
		}
	}
	if v := os.Getenv("SERVER_HOST"); v != "" {
		cfg.Server.Host = v
	}

	// Database
	if v := os.Getenv("DB_HOST"); v != "" {
		cfg.Database.Host = v
	}
	if v := os.Getenv("DB_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.Database.Port = p
		}
	}
	if v := os.Getenv("DB_USER"); v != "" {
		cfg.Database.User = v
	}
	if v := os.Getenv("DB_PASSWORD"); v != "" {
		cfg.Database.Password = v
	}
	if v := os.Getenv("DB_NAME"); v != "" {
		cfg.Database.DBName = v
	}
	if v := os.Getenv("DB_SSLMODE"); v != "" {
		cfg.Database.SSLMode = v
	}

	// TURN
	if v := os.Getenv("TURN_HOST"); v != "" {
		cfg.WebRTC.TurnServer.Host = v
	}
	if v := os.Getenv("TURN_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.WebRTC.TurnServer.Port = p
		}
	}
	if v := os.Getenv("TURN_USERNAME"); v != "" {
		cfg.WebRTC.TurnServer.Username = v
	}
	if v := os.Getenv("TURN_PASSWORD"); v != "" {
		cfg.WebRTC.TurnServer.Password = v
	}

	// MinIO
	if v := os.Getenv("MINIO_ENDPOINT"); v != "" {
		cfg.Recording.MinIO.Endpoint = v
	}
	if v := os.Getenv("MINIO_ACCESS_KEY"); v != "" {
		cfg.Recording.MinIO.AccessKey = v
	}
	if v := os.Getenv("MINIO_SECRET_KEY"); v != "" {
		cfg.Recording.MinIO.SecretKey = v
	}
	if v := os.Getenv("MINIO_BUCKET"); v != "" {
		cfg.Recording.MinIO.Bucket = v
	}

	// FFmpeg
	if v := os.Getenv("FFMPEG_PATH"); v != "" {
		cfg.Transcode.FFmpegPath = v
	}
	if v := os.Getenv("FFPROBE_PATH"); v != "" {
		cfg.Transcode.FFprobePath = v
	}

	// Logging
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		cfg.Logging.Level = strings.ToLower(v)
	}
	if v := os.Getenv("LOG_FILE"); v != "" {
		cfg.Logging.File = v
	}
}
