package dash

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type DASHServer struct {
	mu         sync.RWMutex
	config     *Config
	streams    map[string]*StreamSession
	router     *gin.RouterGroup
}

type StreamSession struct {
	StreamKey   string
	BasePath    string
	ManifestPath string
	CreatedAt   time.Time
	LastAccess  time.Time
	Segments    map[string]*SegmentInfo
}

type SegmentInfo struct {
	Name        string
	Path        string
	Size        int64
	ModTime     time.Time
	ContentType string
}

type ServerStats struct {
	ActiveStreams int
	TotalRequests int64
	TotalBytes    int64
}

func NewDASHServer(config *Config) *DASHServer {
	return &DASHServer{
		config:  config,
		streams: make(map[string]*StreamSession),
	}
}

func (s *DASHServer) SetupRoutes(router *gin.Engine, basePath string) {
	s.router = router.Group(basePath)
	{
		s.router.GET("/:streamKey/manifest.mpd", s.handleManifest)
		s.router.GET("/:streamKey/:segment", s.handleSegment)
		s.router.HEAD("/:streamKey/manifest.mpd", s.handleManifest)
		s.router.HEAD("/:streamKey/:segment", s.handleSegment)
	}

	logger.Info("DASH服务器路由已注册", zap.String("base_path", basePath))
}

func (s *DASHServer) Start() error {
	if !s.config.Enabled {
		logger.Info("DASH服务器已禁用")
		return nil
	}

	if err := os.MkdirAll(s.config.OutputDir, 0755); err != nil {
		return fmt.Errorf("创建DASH输出目录失败: %w", err)
	}

	go s.cleanupLoop()

	logger.Info("DASH服务器已启动",
		zap.String("output_dir", s.config.OutputDir),
		zap.Float64("segment_duration", s.config.SegmentDuration),
	)
	return nil
}

func (s *DASHServer) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for key := range s.streams {
		delete(s.streams, key)
	}

	logger.Info("DASH服务器已停止")
}

func (s *DASHServer) RegisterStream(streamKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	basePath := filepath.Join(s.config.OutputDir, streamKey)
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return fmt.Errorf("创建流目录失败: %w", err)
	}

	s.streams[streamKey] = &StreamSession{
		StreamKey:    streamKey,
		BasePath:     basePath,
		ManifestPath: filepath.Join(basePath, "manifest.mpd"),
		CreatedAt:    time.Now(),
		LastAccess:   time.Now(),
		Segments:     make(map[string]*SegmentInfo),
	}

	logger.Info("DASH流已注册", zap.String("stream_key", streamKey))
	return nil
}

func (s *DASHServer) UnregisterStream(streamKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.streams, streamKey)
	logger.Info("DASH流已注销", zap.String("stream_key", streamKey))
}

func (s *DASHServer) GetStream(streamKey string) (*StreamSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	session, exists := s.streams[streamKey]
	if exists {
		session.LastAccess = time.Now()
	}
	return session, exists
}

func (s *DASHServer) GetStats() *ServerStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stats := &ServerStats{
		ActiveStreams: len(s.streams),
	}
	return stats
}

func (s *DASHServer) handleManifest(c *gin.Context) {
	streamKey := c.Param("streamKey")

	session, exists := s.GetStream(streamKey)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "stream not found"})
		return
	}

	if _, err := os.Stat(session.ManifestPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "manifest not found"})
		return
	}

	c.Header("Content-Type", "application/dash+xml")
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d, must-revalidate", s.config.MaxAgeManifest))
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Expose-Headers", "Content-Length")

	http.ServeFile(c.Writer, c.Request, session.ManifestPath)
}

func (s *DASHServer) handleSegment(c *gin.Context) {
	streamKey := c.Param("streamKey")
	segment := c.Param("segment")

	session, exists := s.GetStream(streamKey)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "stream not found"})
		return
	}

	segmentPath := filepath.Join(session.BasePath, segment)
	if _, err := os.Stat(segmentPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "segment not found"})
		return
	}

	contentType := s.getContentType(segment)
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", s.config.MaxAgeSegment))
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Expose-Headers", "Content-Length")

	http.ServeFile(c.Writer, c.Request, segmentPath)
}

func (s *DASHServer) getContentType(filename string) string {
	ext := filepath.Ext(filename)
	switch ext {
	case ".mpd":
		return "application/dash+xml"
	case ".m4s":
		return "video/iso.segment"
	case ".mp4":
		return "video/mp4"
	default:
		return "application/octet-stream"
	}
}

func (s *DASHServer) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		s.cleanupStaleSessions()
	}
}

func (s *DASHServer) cleanupStaleSessions() {
	s.mu.Lock()
	defer s.mu.Unlock()

	timeout := 30 * time.Minute
	now := time.Now()

	for key, session := range s.streams {
		if now.Sub(session.LastAccess) > timeout {
			delete(s.streams, key)
			logger.Info("DASH流因超时被清理",
				zap.String("stream_key", key),
				zap.Time("last_access", session.LastAccess),
			)
		}
	}
}

func (s *DASHServer) Config() *Config {
	return s.config
}

func (s *DASHServer) ListStreams() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	streams := make([]string, 0, len(s.streams))
	for key := range s.streams {
		streams = append(streams, key)
	}
	return streams
}
