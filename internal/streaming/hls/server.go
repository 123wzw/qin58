package hls

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.uber.org/zap"
)

type HLSServer struct {
	mu         sync.RWMutex
	config     *Config
	logger     *zap.Logger
	streams    map[string]*Stream
	cleaner    *Cleaner
	startedAt  time.Time
}

func NewHLSServer(cfg *Config, logger *zap.Logger) *HLSServer {
	if logger == nil {
		logger = zap.NewNop()
	}

	server := &HLSServer{
		config:  cfg,
		logger:  logger,
		streams: make(map[string]*Stream),
	}

	server.cleaner = NewCleaner(server, 30*time.Second)

	return server
}

func (s *HLSServer) Start() error {
	if err := os.MkdirAll(s.config.OutputDir, 0755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	s.cleaner.Start()
	s.startedAt = time.Now()

	s.logger.Info("HLS server started",
		zap.String("output_dir", s.config.OutputDir),
		zap.Float64("segment_duration", s.config.SegmentDuration),
		zap.Int("playlist_size", s.config.PlaylistSize),
		zap.Bool("ll_hls_enabled", s.config.LLHLS.Enabled),
	)

	return nil
}

func (s *HLSServer) Stop() {
	s.cleaner.Stop()

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, stream := range s.streams {
		stream.Stop()
	}
	s.streams = make(map[string]*Stream)

	s.logger.Info("HLS server stopped")
}

func (s *HLSServer) RegisterStream(streamKey string, qualities []Quality) (*Stream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.streams[streamKey]; exists {
		return nil, fmt.Errorf("stream %s already registered", streamKey)
	}

	streamDir := filepath.Join(s.config.OutputDir, streamKey)
	if err := os.MkdirAll(streamDir, 0755); err != nil {
		return nil, fmt.Errorf("create stream dir: %w", err)
	}

	for _, q := range qualities {
		qualityDir := filepath.Join(streamDir, q.Name)
		if err := os.MkdirAll(qualityDir, 0755); err != nil {
			return nil, fmt.Errorf("create quality dir %s: %w", q.Name, err)
		}
	}

	stream := NewStream(streamKey, s.config, qualities, s.logger)
	s.streams[streamKey] = stream

	s.logger.Info("Stream registered",
		zap.String("stream_key", streamKey),
		zap.Int("qualities", len(qualities)),
	)

	return stream, nil
}

func (s *HLSServer) UnregisterStream(streamKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if stream, exists := s.streams[streamKey]; exists {
		stream.Stop()
		delete(s.streams, streamKey)
		s.logger.Info("Stream unregistered", zap.String("stream_key", streamKey))
	}
}

func (s *HLSServer) GetStream(streamKey string) (*Stream, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stream, exists := s.streams[streamKey]
	return stream, exists
}

func (s *HLSServer) ListStreams() []*Stream {
	s.mu.RLock()
	defer s.mu.RUnlock()

	streams := make([]*Stream, 0, len(s.streams))
	for _, s := range s.streams {
		streams = append(streams, s)
	}
	return streams
}

func (s *HLSServer) GetStreamDir(streamKey string) string {
	return filepath.Join(s.config.OutputDir, streamKey)
}

func (s *HLSServer) GetSegmentPath(streamKey, quality string, segmentNum int) string {
	return filepath.Join(s.config.OutputDir, streamKey, quality, fmt.Sprintf("segment_%03d.ts", segmentNum))
}

func (s *HLSServer) GetPlaylistPath(streamKey, quality string) string {
	return filepath.Join(s.config.OutputDir, streamKey, quality, "index.m3u8")
}

func (s *HLSServer) GetMasterPlaylistPath(streamKey string) string {
	return filepath.Join(s.config.OutputDir, streamKey, "master.m3u8")
}

func (s *HLSServer) Config() *Config {
	return s.config
}

func (s *HLSServer) HTTPHandler() http.Handler {
	return NewHandler(s)
}

func (s *HLSServer) Uptime() time.Duration {
	return time.Since(s.startedAt)
}
