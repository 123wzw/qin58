package hls

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

type Quality struct {
	Name         string
	Width        int
	Height       int
	VideoBitrate string
	AudioBitrate string
	FPS          int
	Bandwidth    int
	Codecs       string
}

type StreamState int

const (
	StateIdle StreamState = iota
	StateStarting
	StateLive
	StateStopped
	StateError
)

func (s StreamState) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateStarting:
		return "starting"
	case StateLive:
		return "live"
	case StateStopped:
		return "stopped"
	case StateError:
		return "error"
	default:
		return "unknown"
	}
}

type Segment struct {
	Number     int
	Quality    string
	Duration   float64
	Size       int64
	Path       string
	CreatedAt  time.Time
	Discontinuity bool
}

type Part struct {
	Number   int
	SegmentNum int
	Duration float64
	Size     int64
	Path     string
	CreatedAt time.Time
	ByteRangeStart int64
	ByteRangeEnd int64
}

type GOP struct {
	Segments []*Segment
	Parts    []*Part
	StartSeq int
}

type Stream struct {
	mu            sync.RWMutex
	streamKey     string
	config        *Config
	qualities     []Quality
	logger        *zap.Logger
	state         atomic.Int32
	segments      map[string][]*Segment
	parts         map[string][]*Part
	gopCache      map[string]*GOP
	mediaSequence map[string]int
	discontinuitySeq map[string]int
	pendingDiscontinuity map[string]bool
	playlistCache map[string]*PlaylistCache
	startedAt     time.Time
	lastActiveAt time.Time
	viewerCount  atomic.Int32
	stopChan     chan struct{}
}

type PlaylistCache struct {
	Content    string
	UpdatedAt  time.Time
	ETag       string
}

func NewStream(streamKey string, cfg *Config, qualities []Quality, logger *zap.Logger) *Stream {
	if logger == nil {
		logger = zap.NewNop()
	}

	s := &Stream{
		streamKey:     streamKey,
		config:        cfg,
		qualities:     qualities,
		logger:        logger,
		segments:      make(map[string][]*Segment),
		parts:         make(map[string][]*Part),
		gopCache:      make(map[string]*GOP),
		mediaSequence: make(map[string]int),
		discontinuitySeq: make(map[string]int),
		pendingDiscontinuity: make(map[string]bool),
		playlistCache: make(map[string]*PlaylistCache),
		stopChan:      make(chan struct{}),
		startedAt:     time.Now(),
		lastActiveAt: time.Now(),
	}

	s.state.Store(int32(StateIdle))

	for _, q := range qualities {
		s.segments[q.Name] = make([]*Segment, 0)
		s.parts[q.Name] = make([]*Part, 0)
		s.mediaSequence[q.Name] = 0
		s.discontinuitySeq[q.Name] = 0
		s.pendingDiscontinuity[q.Name] = false
	}

	return s
}

func (s *Stream) Start() {
	s.state.Store(int32(StateLive))
	s.startedAt = time.Now()
	s.lastActiveAt = time.Now()
	s.logger.Info("Stream started", zap.String("stream_key", s.streamKey))
}

func (s *Stream) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldMediaSeq := make(map[string]int)
	for q, seq := range s.mediaSequence {
		oldMediaSeq[q] = seq + len(s.segments[q])
	}

	s.segments = make(map[string][]*Segment)
	s.parts = make(map[string][]*Part)
	s.gopCache = make(map[string]*GOP)

	for _, q := range s.qualities {
		s.segments[q.Name] = make([]*Segment, 0)
		s.parts[q.Name] = make([]*Part, 0)
		s.mediaSequence[q.Name] = oldMediaSeq[q.Name]
		s.discontinuitySeq[q.Name]++
		s.pendingDiscontinuity[q.Name] = true
		delete(s.playlistCache, q.Name)
		delete(s.playlistCache, "master")
	}

	s.lastActiveAt = time.Now()

	s.logger.Info("Stream reset for reconnection",
		zap.String("stream_key", s.streamKey),
		zap.Int("quality_count", len(s.qualities)),
	)
}

func (s *Stream) Stop() {
	s.state.Store(int32(StateStopped))
	select {
	case <-s.stopChan:
	default:
		close(s.stopChan)
	}
	s.logger.Info("Stream stopped", zap.String("stream_key", s.streamKey))
}

func (s *Stream) State() StreamState {
	return StreamState(s.state.Load())
}

func (s *Stream) StreamKey() string {
	return s.streamKey
}

func (s *Stream) Qualities() []Quality {
	return s.qualities
}

func (s *Stream) StartedAt() time.Time {
	return s.startedAt
}

func (s *Stream) LastActiveAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastActiveAt
}

func (s *Stream) AddSegment(quality string, segment *Segment) {
	s.mu.Lock()
	defer s.mu.Unlock()

	segments, exists := s.segments[quality]
	if !exists {
		return
	}

	if s.pendingDiscontinuity[quality] {
		segment.Discontinuity = true
		s.pendingDiscontinuity[quality] = false
		s.logger.Info("Discontinuity marked on first segment after reset",
			zap.String("stream_key", s.streamKey),
			zap.String("quality", quality),
			zap.Int("segment_number", segment.Number),
		)
	}

	segments = append(segments, segment)

	maxSegments := s.config.PlaylistSize + 2
	if len(segments) > maxSegments {
		segments = segments[len(segments)-maxSegments:]
		s.mediaSequence[quality]++
	}

	s.segments[quality] = segments
	s.lastActiveAt = time.Now()
	delete(s.playlistCache, quality)
	delete(s.playlistCache, "master")

	s.logger.Debug("Segment added",
		zap.String("stream_key", s.streamKey),
		zap.String("quality", quality),
		zap.Int("number", segment.Number),
		zap.Float64("duration", segment.Duration),
		zap.Bool("discontinuity", segment.Discontinuity),
	)
}

func (s *Stream) GetPlaylistCache(cacheKey string) (*PlaylistCache, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cached, ok := s.playlistCache[cacheKey]
	return cached, ok
}

func (s *Stream) SetPlaylistCache(cacheKey string, content string, etag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playlistCache[cacheKey] = &PlaylistCache{
		Content:   content,
		UpdatedAt: time.Now(),
		ETag:      etag,
	}
}

func (s *Stream) InvalidatePlaylistCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playlistCache = make(map[string]*PlaylistCache)
}

func (s *Stream) AddPart(quality string, part *Part) {
	s.mu.Lock()
	defer s.mu.Unlock()

	parts, exists := s.parts[quality]
	if !exists {
		return
	}

	parts = append(parts, part)

	maxParts := s.config.PlaylistSize * 10
	if len(parts) > maxParts {
		parts = parts[len(parts)-maxParts:]
	}

	s.parts[quality] = parts
	s.lastActiveAt = time.Now()
}

func (s *Stream) GetSegments(quality string) []*Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	segments, exists := s.segments[quality]
	if !exists || len(segments) == 0 {
		return nil
	}

	return segments
}

func (s *Stream) GetParts(quality string) []*Part {
	s.mu.RLock()
	defer s.mu.RUnlock()

	parts, exists := s.parts[quality]
	if !exists || len(parts) == 0 {
		return nil
	}

	return parts
}

func (s *Stream) GetMediaSequence(quality string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mediaSequence[quality]
}

func (s *Stream) GetLatestSegment(quality string) *Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	segments, exists := s.segments[quality]
	if !exists || len(segments) == 0 {
		return nil
	}

	return segments[len(segments)-1]
}

func (s *Stream) GetLatestPart(quality string) *Part {
	s.mu.RLock()
	defer s.mu.RUnlock()

	parts, exists := s.parts[quality]
	if !exists || len(parts) == 0 {
		return nil
	}

	return parts[len(parts)-1]
}

func (s *Stream) SetGOPCache(quality string, gop *GOP) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gopCache[quality] = gop
}

func (s *Stream) GetGOPCache(quality string) *GOP {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gopCache[quality]
}

func (s *Stream) IncrementViewer() {
	s.viewerCount.Add(1)
}

func (s *Stream) DecrementViewer() {
	s.viewerCount.Add(-1)
}

func (s *Stream) ViewerCount() int {
	return int(s.viewerCount.Load())
}

func (s *Stream) GetDuration(quality string) float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	segments, exists := s.segments[quality]
	if !exists {
		return 0
	}

	var total float64
	for _, seg := range segments {
		total += seg.Duration
	}
	return total
}

func (s *Stream) GetStreamDir() string {
	return filepath.Join(s.config.OutputDir, s.streamKey)
}

func (s *Stream) GetQualityDir(quality string) string {
	return filepath.Join(s.config.OutputDir, s.streamKey, quality)
}

func (s *Stream) MarkDiscontinuity(quality string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.discontinuitySeq[quality]++
}

func (s *Stream) GetDiscontinuitySequence(quality string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.discontinuitySeq[quality]
}
