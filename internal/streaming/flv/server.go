package flv

import (
	"bytes"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type FLVServer struct {
	mu         sync.RWMutex
	config     *Config
	streams    map[string]*StreamPublisher
	router     *gin.RouterGroup
	wg         sync.WaitGroup
	stopChan   chan struct{}
	running    bool
}

type StreamPublisher struct {
	streamKey   string
	publisher   io.Writer
	clients     *ClientManager
	gopCache    *GOPCache
	startedAt   time.Time
	lastPacket  time.Time
	stopChan    chan struct{}
	videoCodec  string
	audioCodec  string
	width        int
	height       int
	fps          float64
	videoBitrate int
	audioBitrate int
	hasVideo    bool
	hasAudio    bool
	totalPackets int64
	totalBytes   int64
	metadataSent bool
}

type ServerStats struct {
	ActiveStreams   int
	TotalClients  int
	TotalBytes    int64
	TotalPackets  int64
}

type StreamStats struct {
	StreamKey    string
	ClientCount  int
	StartedAt    time.Time
	LastPacket   time.Time
	Duration     time.Duration
	TotalBytes   int64
	TotalPackets int64
	HasVideo     bool
	HasAudio     bool
	Width        int
	Height       int
	FPS          float64
	GOPCount     int
	GOPSize      int
}

func NewFLVServer(config *Config) *FLVServer {
	return &FLVServer{
		config:   config,
		streams:  make(map[string]*StreamPublisher),
		stopChan: make(chan struct{}),
	}
}

func (s *FLVServer) SetupRoutes(router *gin.Engine, basePath string) {
	s.router = router.Group(basePath)
	{
		s.router.GET("/:streamKey.flv", s.handleFLV)
		s.router.GET("/:streamKey/stats", s.handleStreamStats)
		s.router.GET("/stats", s.handleServerStats)
	}

	logger.Info("FLV服务器路由已注册", zap.String("base_path", basePath))
}

func (s *FLVServer) Start() error {
	if !s.config.Enabled {
		logger.Info("FLV服务器已禁用")
		return nil
	}

	s.running = true
	go s.heartbeatLoop()

	logger.Info("FLV服务器已启动",
		zap.Int("max_clients", s.config.MaxClients),
		zap.Int("max_gop_cache", s.config.MaxGOPCache),
		zap.Bool("gop_cache_enabled", s.config.GOPCache),
	)
	return nil
}

func (s *FLVServer) Stop() {
	if !s.running {
		return
	}

	s.mu.Lock()
	s.running = false
	close(s.stopChan)

	for key, stream := range s.streams {
		stream.Close()
		delete(s.streams, key)
	}

	s.mu.Unlock()
	s.wg.Wait()

	logger.Info("FLV服务器已停止")
}

func (s *FLVServer) ResetStream(streamKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	stream, exists := s.streams[streamKey]
	if !exists {
		return nil
	}

	logger.Info("Resetting FLV stream for publisher reconnection",
		zap.String("stream_key", streamKey),
		zap.Int("current_clients", stream.clients.Count()),
	)

	maxGOP := s.config.MaxGOPCache
	stream.gopCache = NewGOPCache(maxGOP)
	stream.startedAt = time.Now()
	stream.lastPacket = time.Now()
	stream.metadataSent = false
	stream.totalBytes = 0
	stream.totalPackets = 0

	logger.Info("FLV stream reset complete",
		zap.String("stream_key", streamKey),
	)
	return nil
}

func (s *FLVServer) GetStream(streamKey string) (*StreamPublisher, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stream, exists := s.streams[streamKey]
	return stream, exists
}

func (s *FLVServer) CreateStream(streamKey string) (*StreamPublisher, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.streams[streamKey]; exists {
		return nil, fmt.Errorf("stream %s already exists", streamKey)
	}

	stream := &StreamPublisher{
		streamKey:  streamKey,
		clients:    NewClientManager(s.config.MaxClients),
		gopCache:   NewGOPCache(s.config.MaxGOPCache),
		startedAt:  time.Now(),
		lastPacket: time.Now(),
		stopChan:   make(chan struct{}),
		hasVideo:   true,
		hasAudio:   true,
	}

	s.streams[streamKey] = stream

	logger.Info("FLV流已创建", zap.String("stream_key", streamKey))
	return stream, nil
}

func (s *FLVServer) RemoveStream(streamKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stream, exists := s.streams[streamKey]
	if !exists {
		return
	}

	stream.Close()
	delete(s.streams, streamKey)

	logger.Info("FLV流已删除",
		zap.String("stream_key", streamKey),
		zap.Int("client_count", stream.clients.Count()),
	)
}

func (s *FLVServer) GetStream(streamKey string) (*StreamPublisher, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stream, exists := s.streams[streamKey]
	return stream, exists
}

func (s *FLVServer) AddClient(streamKey string, c *gin.Context) (*Client, error) {
	stream, exists := s.GetStream(streamKey)
	if !exists {
		return nil, fmt.Errorf("stream %s not found", streamKey)
	}

	clientID := uuid.New().String()
	client := NewClient(clientID, streamKey, c)

	if !stream.clients.Add(client) {
		return nil, fmt.Errorf("failed to add client, server is full")
	}

	initialData := stream.gopCache.BuildInitialBuffer()
	if len(initialData) > 0 {
		if !client.Send(initialData) {
			logger.Warn("发送初始缓存数据失败", zap.String("client_id", clientID))
		}
	}

	client.Start()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		<-client.Done()
		stream.clients.Remove(clientID)
	}()

	return client, nil
}

func (s *FLVServer) PublishData(streamKey string, data []byte) error {
	stream, exists := s.GetStream(streamKey)
	if !exists {
		return fmt.Errorf("stream %s not found", streamKey)
	}

	return stream.Publish(data)
}

func (s *FLVServer) ListStreams() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	streams := make([]string, 0, len(s.streams))
	for key := range s.streams {
		streams = append(streams, key)
	}
	return streams
}

func (s *FLVServer) GetStats() *ServerStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stats := &ServerStats{
		ActiveStreams: len(s.streams),
	}

	totalClients := 0
	for _, stream := range s.streams {
		clientStats := stream.clients.Stats()
		if count, ok := clientStats["current_clients"].(int); ok {
			totalClients += count
		}
		stats.TotalBytes += stream.totalBytes
		stats.TotalPackets += stream.totalPackets
	}
	stats.TotalClients = totalClients

	return stats
}

func (sp *StreamPublisher) Publish(data []byte) error {
	reader := bytes.NewReader(data)

	for {
		tag, err := ParseFLVTag(reader)
		if err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("parse flv tag: %w", err)
		}

		sp.processTag(tag)
	}

	sp.lastPacket = time.Now()
	atomic.AddInt64(&sp.totalBytes, int64(len(data)))

	return nil
}

func (sp *StreamPublisher) processTag(tag *FLVTag) {
	tagBytes := BuildFLVTag(tag.Header.TagType, tag.Data, tag.Timestamp)

	switch tag.Header.TagType {
	case FLVTagTypeScript:
		if !sp.metadataSent {
			sp.gopCache.SetScriptData(tagBytes)
			sp.metadataSent = true
		}
	case FLVTagTypeVideo:
		if tag.IsSeqHeader {
			sp.gopCache.SetVideoSeqHeader(tagBytes)
		}
		sp.gopCache.AddTag(tag)
	case FLVTagTypeAudio:
		if tag.IsSeqHeader {
			sp.gopCache.SetAudioSeqHeader(tagBytes)
		}
		sp.gopCache.AddTag(tag)
	}

	sp.clients.Broadcast(tagBytes)
	atomic.AddInt64(&sp.totalPackets, 1)
}

func (sp *StreamPublisher) Close() {
	select {
	case <-sp.stopChan:
		return
	default:
		close(sp.stopChan)
	}

	sp.clients.CloseAll()
}

func (sp *StreamPublisher) IsRunning() bool {
	select {
	case <-sp.stopChan:
		return false
	default:
		return true
	}
}

func (sp *StreamPublisher) ClientCount() int {
	return sp.clients.Count()
}

func (sp *StreamPublisher) Stats() *StreamStats {
	return &StreamStats{
		StreamKey:    sp.streamKey,
		ClientCount:  sp.clients.Count(),
		StartedAt:    sp.startedAt,
		LastPacket: sp.lastPacket,
		Duration:   time.Since(sp.startedAt),
		TotalBytes:   atomic.LoadInt64(&sp.totalBytes),
		TotalPackets: atomic.LoadInt64(&sp.totalPackets),
		HasVideo:     sp.hasVideo,
		HasAudio:     sp.hasAudio,
		Width:        sp.width,
		Height:       sp.height,
		FPS:          sp.fps,
		GOPCount:     sp.gopCache.GetGOPCount(),
		GOPSize:      sp.gopCache.GetTotalSize(),
	}
}

func (sp *StreamPublisher) SetVideoInfo(width, height int, fps float64, bitrate int) {
	sp.width = width
	sp.height = height
	sp.fps = fps
	sp.videoBitrate = bitrate
}

func (sp *StreamPublisher) SetAudioInfo(bitrate int) {
	sp.audioBitrate = bitrate
}

func (s *FLVServer) handleFLV(c *gin.Context) {
	streamKey := c.Param("streamKey")

	logger.Debug("FLV流请求",
		zap.String("stream_key", streamKey),
		zap.String("remote_addr", c.ClientIP()),
	)

	_, exists := s.GetStream(streamKey)
	if !exists {
		c.JSON(404, gin.H{"error": "stream not found"})
		return
	}

	c.Header("Content-Type", "video/x-flv")
	c.Header("Transfer-Encoding", "chunked")
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "Range")
	c.Header("Connection", "keep-alive")

	c.Status(200)

	client, err := s.AddClient(streamKey, c)
	if err != nil {
		logger.Error("添加FLV客户端失败",
			zap.String("stream_key", streamKey),
			zap.Error(err),
		)
		return
	}

	<-client.Done()
}

func (s *FLVServer) handleStreamStats(c *gin.Context) {
	streamKey := c.Param("streamKey")

	stream, exists := s.GetStream(streamKey)
	if !exists {
		c.JSON(404, gin.H{"error": "stream not found"})
		return
	}

	stats := stream.Stats()
	c.JSON(200, gin.H{
		"stream_key":    stats.StreamKey,
		"client_count": stats.ClientCount,
		"started_at":   stats.StartedAt,
		"last_packet":  stats.LastPacket,
		"duration":     stats.Duration.Seconds(),
		"total_bytes":   stats.TotalBytes,
		"total_packets": stats.TotalPackets,
		"has_video":    stats.HasVideo,
		"has_audio":    stats.HasAudio,
		"width":        stats.Width,
		"height":       stats.Height,
		"fps":          stats.FPS,
		"gop_count":   stats.GOPCount,
		"gop_size":    stats.GOPSize,
		"clients":      stream.clients.List(),
	})
}

func (s *FLVServer) handleServerStats(c *gin.Context) {
	stats := s.GetStats()

	streamDetails := make([]gin.H, 0)
	for _, key := range s.ListStreams() {
		if stream, ok := s.GetStream(key); ok {
			streamStats := stream.Stats()
			streamDetails = append(streamDetails, gin.H{
				"stream_key":   streamStats.StreamKey,
				"client_count": streamStats.ClientCount,
				"duration":    streamStats.Duration.Seconds(),
			})
		}
	}

	c.JSON(200, gin.H{
		"active_streams": stats.ActiveStreams,
		"total_clients":  stats.TotalClients,
		"total_bytes":    stats.TotalBytes,
		"total_packets":  stats.TotalPackets,
		"streams":       streamDetails,
		"config": gin.H{
			"max_clients":      s.config.MaxClients,
			"max_gop_cache":   s.config.MaxGOPCache,
			"gop_cache_enabled": s.config.GOPCache,
			"heartbeat_interval": s.config.HeartbeatInterval,
		},
	})
}

func (s *FLVServer) heartbeatLoop() {
	ticker := time.NewTicker(time.Duration(s.config.HeartbeatInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.cleanupStaleStreams()
			s.cleanupInactiveClients()
		}
	}
}

func (s *FLVServer) cleanupStaleStreams() {
	s.mu.Lock()
	defer s.mu.Unlock()

	timeout := time.Duration(s.config.ReadTimeout) * time.Second
	now := time.Now()

	for key, stream := range s.streams {
		if now.Sub(stream.lastPacket) > timeout {
			logger.Info("FLV流因超时被清理",
				zap.String("stream_key", key),
				zap.Time("last_packet", stream.lastPacket),
			)
			stream.Close()
			delete(s.streams, key)
		}
	}
}

func (s *FLVServer) cleanupInactiveClients() {
	s.mu.RLock()
	streams := make([]*StreamPublisher, 0, len(s.streams))
	for _, stream := range s.streams {
		streams = append(streams, stream)
	}
	s.mu.RUnlock()

	timeout := time.Duration(s.config.WriteTimeout) * time.Second
	for _, stream := range streams {
		stream.clients.CleanupInactive(timeout)
	}
}

func (s *FLVServer) Config() *Config {
	return s.config
}
