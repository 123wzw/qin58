package recording

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

// MinIOClient MinIO客户端封装
type MinIOClient struct {
	client     *minio.Client
	config     *MinIOConfig
	bucketName string
}

// NewMinIOClient 创建新的MinIO客户端
func NewMinIOClient(config *MinIOConfig) (*MinIOClient, error) {
	client, err := minio.New(config.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""),
		Secure: config.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client failed: %w", err)
	}

	return &MinIOClient{
		client:     client,
		config:     config,
		bucketName: config.Bucket,
	}, nil
}

// EnsureBucket 确保bucket存在，不存在则创建
func (m *MinIOClient) EnsureBucket(ctx context.Context) error {
	exists, err := m.client.BucketExists(ctx, m.bucketName)
	if err != nil {
		return fmt.Errorf("check bucket exists failed: %w", err)
	}

	if !exists {
		err = m.client.MakeBucket(ctx, m.bucketName, minio.MakeBucketOptions{})
		if err != nil {
			return fmt.Errorf("create bucket failed: %w", err)
		}
		logger.Info("MinIO bucket创建成功",
			zap.String("bucket", m.bucketName),
			zap.String("endpoint", m.config.Endpoint),
		)
	}

	return nil
}

// UploadProgress 上传进度
type UploadProgress struct {
	TotalSize    int64   `json:"total_size"`
	UploadedSize int64   `json:"uploaded_size"`
	Percentage   float64 `json:"percentage"`
	StartTime    time.Time `json:"start_time"`
}

// progressReader 带进度的reader
type progressReader struct {
	reader     io.Reader
	totalSize  int64
	uploaded   int64
	progressCh chan<- UploadProgress
	startTime  time.Time
}

func (r *progressReader) Read(p []byte) (n int, err error) {
	n, err = r.reader.Read(p)
	if n > 0 {
		r.uploaded += int64(n)
		if r.progressCh != nil {
			percentage := 0.0
			if r.totalSize > 0 {
				percentage = float64(r.uploaded) / float64(r.totalSize) * 100
			}
			select {
			case r.progressCh <- UploadProgress{
				TotalSize:    r.totalSize,
				UploadedSize: r.uploaded,
				Percentage:   percentage,
				StartTime:    r.startTime,
			}:
			default:
			}
		}
	}
	return
}

// UploadFile 上传文件到MinIO（支持分片上传）
func (m *MinIOClient) UploadFile(ctx context.Context, filePath, objectKey string, contentType string,
	progressCh chan<- UploadProgress) (int64, error) {

	file, err := os.Open(filePath)
	if err != nil {
		return 0, fmt.Errorf("open file failed: %w", err)
	}
	defer file.Close()

	fileInfo, err := file.Stat()
	if err != nil {
		return 0, fmt.Errorf("get file stat failed: %w", err)
	}

	if contentType == "" {
		contentType = "video/mp4"
	}

	reader := &progressReader{
		reader:     file,
		totalSize:  fileInfo.Size(),
		progressCh: progressCh,
		startTime:  time.Now(),
	}

	opts := minio.PutObjectOptions{
		ContentType: contentType,
		PartSize:    64 * 1024 * 1024,
	}

	uploadInfo, err := m.client.PutObject(ctx, m.bucketName, objectKey, reader, fileInfo.Size(), opts)
	if err != nil {
		return 0, fmt.Errorf("upload file failed: %w", err)
	}

	logger.Info("文件上传完成",
		zap.String("file", filepath.Base(filePath)),
		zap.String("object_key", objectKey),
		zap.Int64("size", uploadInfo.Size),
	)

	return uploadInfo.Size, nil
}

// UploadFileWithRetry 带重试的文件上传
func (m *MinIOClient) UploadFileWithRetry(ctx context.Context, filePath, objectKey string,
	contentType string, maxRetry int, retryInterval time.Duration,
	progressCh chan<- UploadProgress) (int64, error) {

	var lastErr error
	var uploadedSize int64

	for attempt := 0; attempt <= maxRetry; attempt++ {
		if attempt > 0 {
			logger.Warn("重试上传",
				zap.String("file", filepath.Base(filePath)),
				zap.Int("attempt", attempt),
				zap.Error(lastErr),
			)
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(retryInterval):
			}
		}

		size, err := m.UploadFile(ctx, filePath, objectKey, contentType, progressCh)
		if err == nil {
			return size, nil
		}

		lastErr = err
		uploadedSize = size
	}

	return uploadedSize, fmt.Errorf("upload failed after %d attempts: %w", maxRetry+1, lastErr)
}

// GeneratePresignedURL 生成预签名URL用于下载
func (m *MinIOClient) GeneratePresignedURL(ctx context.Context, objectKey string, expires time.Duration) (string, error) {
	reqParams := make(url.Values)

	presignedURL, err := m.client.PresignedGetObject(ctx, m.bucketName, objectKey, expires, reqParams)
	if err != nil {
		return "", fmt.Errorf("generate presigned url failed: %w", err)
	}

	return presignedURL.String(), nil
}

// DeleteObject 删除对象
func (m *MinIOClient) DeleteObject(ctx context.Context, objectKey string) error {
	err := m.client.RemoveObject(ctx, m.bucketName, objectKey, minio.RemoveObjectOptions{})
	if err != nil {
		return fmt.Errorf("delete object failed: %w", err)
	}
	return nil
}

// ObjectExists 检查对象是否存在
func (m *MinIOClient) ObjectExists(ctx context.Context, objectKey string) (bool, error) {
	_, err := m.client.StatObject(ctx, m.bucketName, objectKey, minio.StatObjectOptions{})
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return false, nil
		}
		return false, fmt.Errorf("stat object failed: %w", err)
	}
	return true, nil
}

// GetObjectInfo 获取对象信息
func (m *MinIOClient) GetObjectInfo(ctx context.Context, objectKey string) (minio.ObjectInfo, error) {
	info, err := m.client.StatObject(ctx, m.bucketName, objectKey, minio.StatObjectOptions{})
	if err != nil {
		return minio.ObjectInfo{}, fmt.Errorf("stat object failed: %w", err)
	}
	return info, nil
}

// ListObjects 列出对象
func (m *MinIOClient) ListObjects(ctx context.Context, prefix string) <-chan minio.ObjectInfo {
	return m.client.ListObjects(ctx, m.bucketName, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
	})
}

// GetBucketName 获取bucket名称
func (m *MinIOClient) GetBucketName() string {
	return m.bucketName
}

// Client 获取原始MinIO客户端
func (m *MinIOClient) Client() *minio.Client {
	return m.client
}
