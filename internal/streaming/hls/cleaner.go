package hls

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

type Cleaner struct {
	mu       sync.RWMutex
	server   *HLSServer
	logger   *zap.Logger
	interval time.Duration
	stopChan chan struct{}
}

func NewCleaner(server *HLSServer, interval time.Duration) *Cleaner {
	return &Cleaner{
		server:   server,
		logger:   server.logger,
		interval: interval,
		stopChan: make(chan struct{}),
	}
}

func (c *Cleaner) Start() {
	go c.cleanLoop()
	c.logger.Info("Cleaner started", zap.Duration("interval", c.interval))
}

func (c *Cleaner) Stop() {
	select {
	case <-c.stopChan:
	default:
		close(c.stopChan)
	}
	c.logger.Info("Cleaner stopped")
}

func (c *Cleaner) cleanLoop() {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	for {
		select {
		case <-c.stopChan:
			return
		case <-ticker.C:
			c.cleanOldFiles()
			c.cleanIdleStreams()
		}
	}
}

func (c *Cleaner) cleanOldFiles() {
	c.mu.RLock()
	streams := c.server.ListStreams()
	c.mu.RUnlock()

	for _, stream := range streams {
		if stream.State() == StateStopped {
			continue
		}

		for _, quality := range stream.Qualities() {
			c.cleanQualityDir(stream, quality.Name)
		}
	}
}

func (c *Cleaner) cleanQualityDir(stream *Stream, quality string) {
	dir := filepath.Join(c.server.Config().OutputDir, stream.StreamKey(), quality)
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	segments := stream.GetSegments(quality)
	keepSegments := make(map[int]bool)
	for _, seg := range segments {
		keepSegments[seg.Number] = true
	}

	maxAge := time.Duration(c.server.Config().PlaylistSize+3) *
		time.Duration(c.server.Config().SegmentDuration) * time.Second

	for _, f := range files {
		if f.IsDir() {
			continue
		}

		name := f.Name()
		if !strings.HasPrefix(name, "segment_") || !strings.HasSuffix(name, ".ts") {
			continue
		}

		num, ok := ParseSegmentNumber(name)
		if !ok {
			continue
		}

		if !keepSegments[num] {
			info, err := f.Info()
			if err != nil {
				continue
			}

			if time.Since(info.ModTime()) > maxAge {
				filePath := filepath.Join(dir, name)
				if err := os.Remove(filePath); err == nil {
					c.logger.Debug("Old segment removed",
						zap.String("stream_key", stream.StreamKey()),
						zap.String("quality", quality),
						zap.Int("segment", num),
					)
				}
			}
		}
	}
}

func (c *Cleaner) cleanIdleStreams() {
	c.mu.RLock()
	streams := c.server.ListStreams()
	c.mu.RUnlock()

	idleTimeout := 5 * time.Minute
	now := time.Now()

	for _, stream := range streams {
		if stream.State() == StateStopped {
			continue
		}

		if stream.ViewerCount() > 0 {
			continue
		}

		lastActive := stream.LastActiveAt()
		if now.Sub(lastActive) > idleTimeout {
			c.logger.Info("Removing idle stream",
				zap.String("stream_key", stream.StreamKey()),
				zap.Duration("idle_time", now.Sub(lastActive)),
			)

			c.server.UnregisterStream(stream.StreamKey())
			c.deleteStreamDir(stream.StreamKey())
		}
	}
}

func (c *Cleaner) deleteStreamDir(streamKey string) {
	dir := filepath.Join(c.server.Config().OutputDir, streamKey)

	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, f := range files {
		if f.IsDir() {
			subDir := filepath.Join(dir, f.Name())
			subFiles, err := os.ReadDir(subDir)
			if err != nil {
				continue
			}
			for _, sf := range subFiles {
				_ = os.Remove(filepath.Join(subDir, sf.Name()))
			}
			_ = os.Remove(subDir)
		} else {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}

	_ = os.Remove(dir)

	c.logger.Info("Stream directory deleted",
		zap.String("stream_key", streamKey),
	)
}

func (c *Cleaner) CleanAll() {
	c.mu.RLock()
	streams := c.server.ListStreams()
	c.mu.RUnlock()

	for _, stream := range streams {
		c.deleteStreamDir(stream.StreamKey())
	}
}

func (c *Cleaner) CleanStream(streamKey string) {
	c.deleteStreamDir(streamKey)
}
