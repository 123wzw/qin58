package recording

import (
	"time"
)

// Config 录制服务配置
type Config struct {
	OutputDir       string        `yaml:"output_dir"`
	AutoDeleteLocal bool          `yaml:"auto_delete_local"`
	RetentionDays   int           `yaml:"retention_days"`
	MinIO           MinIOConfig   `yaml:"minio"`
	UploadPartSize  int64         `yaml:"upload_part_size"`
	MaxUploadRetry  int           `yaml:"max_upload_retry"`
	UploadRetryInterval time.Duration `yaml:"upload_retry_interval"`
	CleanupInterval time.Duration `yaml:"cleanup_interval"`
}

// MinIOConfig MinIO对象存储配置
type MinIOConfig struct {
	Endpoint  string `yaml:"endpoint"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Bucket    string `yaml:"bucket"`
	UseSSL    bool   `yaml:"use_ssl"`
}

// DefaultConfig 默认录制配置
func DefaultConfig() *Config {
	return &Config{
		OutputDir:          "./data/recordings",
		AutoDeleteLocal:    true,
		RetentionDays:      30,
		UploadPartSize:     64 * 1024 * 1024,
		MaxUploadRetry:     3,
		UploadRetryInterval: 5 * time.Second,
		CleanupInterval:    1 * time.Hour,
	}
}
