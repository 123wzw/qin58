package hls

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

type SegmentManager struct {
	mu          sync.RWMutex
	config      *Config
	logger      *zap.Logger
	server      *HLSServer
	fileMonitor *FileMonitor
}

type FileMonitor struct {
	mu         sync.RWMutex
	server     *HLSServer
	stopChan   chan struct{}
	interval   time.Duration
	lastScan   map[string]time.Time
}

func NewSegmentManager(server *HLSServer, cfg *Config, logger *zap.Logger) *SegmentManager {
	if logger == nil {
		logger = zap.NewNop()
	}

	sm := &SegmentManager{
		config: cfg,
		logger: logger,
		server: server,
	}

	sm.fileMonitor = &FileMonitor{
		server:   server,
		stopChan: make(chan struct{}),
		interval: 2 * time.Second,
		lastScan: make(map[string]time.Time),
	}

	return sm
}

func (sm *SegmentManager) Start() {
	sm.fileMonitor.Start()
}

func (sm *SegmentManager) Stop() {
	sm.fileMonitor.Stop()
}

func (sm *SegmentManager) ReadSegment(streamKey, quality string, segmentNum int) (io.ReadCloser, int64, error) {
	segPath := sm.server.GetSegmentPath(streamKey, quality, segmentNum)
	return sm.readFile(segPath)
}

func (sm *SegmentManager) ReadSegmentRange(streamKey, quality string, segmentNum int, offset, length int64) (io.ReadCloser, int64, error) {
	segPath := sm.server.GetSegmentPath(streamKey, quality, segmentNum)

	file, err := os.Open(segPath)
	if err != nil {
		return nil, 0, err
	}

	if offset > 0 {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			file.Close()
			return nil, 0, err
		}
	}

	var reader io.ReadCloser = file
	if length > 0 {
		reader = &limitedReadCloser{
			Reader: io.LimitReader(file, length),
			Closer: file,
		}
	}

	return reader, length, nil
}

func (sm *SegmentManager) GetSegmentSize(streamKey, quality string, segmentNum int) (int64, error) {
	segPath := sm.server.GetSegmentPath(streamKey, quality, segmentNum)
	return sm.getFileSize(segPath)
}

func (sm *SegmentManager) SegmentExists(streamKey, quality string, segmentNum int) bool {
	segPath := sm.server.GetSegmentPath(streamKey, quality, segmentNum)
	_, err := os.Stat(segPath)
	return err == nil
}

func (sm *SegmentManager) readFile(path string) (io.ReadCloser, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}

	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, err
	}

	return file, stat.Size(), nil
}

func (sm *SegmentManager) getFileSize(path string) (int64, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return stat.Size(), nil
}

func (sm *SegmentManager) ScanSegments(streamKey, quality string) ([]*Segment, error) {
	dir := filepath.Join(sm.config.OutputDir, streamKey, quality)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	segments := make([]*Segment, 0)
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

		info, err := f.Info()
		if err != nil {
			continue
		}

		seg := &Segment{
			Number:    num,
			Quality:   quality,
			Duration:  sm.config.SegmentDuration,
			Size:      info.Size(),
			Path:      filepath.Join(dir, name),
			CreatedAt: info.ModTime(),
		}

		segments = append(segments, seg)
	}

	sort.Slice(segments, func(i, j int) bool {
		return segments[i].Number < segments[j].Number
	})

	return segments, nil
}

func (sm *SegmentManager) UpdateStreamFromDisk(streamKey string) error {
	stream, exists := sm.server.GetStream(streamKey)
	if !exists {
		return fmt.Errorf("stream %s not found", streamKey)
	}

	for _, quality := range stream.Qualities() {
		segments, err := sm.ScanSegments(streamKey, quality.Name)
		if err != nil {
			continue
		}

		for _, seg := range segments {
			stream.AddSegment(quality.Name, seg)
		}
	}

	return nil
}

func (fm *FileMonitor) Start() {
	go fm.monitorLoop()
}

func (fm *FileMonitor) Stop() {
	select {
	case <-fm.stopChan:
	default:
		close(fm.stopChan)
	}
}

func (fm *FileMonitor) monitorLoop() {
	ticker := time.NewTicker(fm.interval)
	defer ticker.Stop()

	for {
		select {
		case <-fm.stopChan:
			return
		case <-ticker.C:
			fm.checkFiles()
		}
	}
}

func (fm *FileMonitor) checkFiles() {
	streams := fm.server.ListStreams()
	now := time.Now()

	for _, stream := range streams {
		if stream.State() != StateLive {
			continue
		}

		for _, quality := range stream.Qualities() {
			dir := filepath.Join(fm.server.Config().OutputDir, stream.StreamKey(), quality.Name)
			scanKey := stream.StreamKey() + "/" + quality.Name

			lastScan := fm.lastScan[scanKey]
			hasUpdates := false
			newestModTime := lastScan

			files, err := os.ReadDir(dir)
			if err != nil {
				continue
			}

			existingSegs := stream.GetSegments(quality.Name)
			existingSet := make(map[int]bool, len(existingSegs))
			for _, s := range existingSegs {
				existingSet[s.Number] = true
			}

			for _, f := range files {
				if f.IsDir() {
					continue
				}

				name := f.Name()
				if !strings.HasPrefix(name, "segment_") || !strings.HasSuffix(name, ".ts") {
					continue
				}

				info, err := f.Info()
				if err != nil {
					continue
				}

				if info.ModTime().After(newestModTime) {
					newestModTime = info.ModTime()
				}

				num, ok := ParseSegmentNumber(name)
				if !ok {
					continue
				}

				if existingSet[num] {
					continue
				}

				seg := &Segment{
					Number:    num,
					Quality:   quality.Name,
					Duration:  fm.server.Config().SegmentDuration,
					Size:      info.Size(),
					Path:      filepath.Join(dir, name),
					CreatedAt: info.ModTime(),
				}
				stream.AddSegment(quality.Name, seg)
				hasUpdates = true

				if fm.server.Config().LLHLS.Enabled && info.ModTime().After(lastScan) {
					fm.checkParts(stream, quality.Name, num, info)
				}
			}

			if hasUpdates || newestModTime.After(lastScan) {
				fm.lastScan[scanKey] = newestModTime
			}
		}
	}

	_ = now
}

func (fm *FileMonitor) checkParts(stream *Stream, quality string, segmentNum int, fileInfo os.FileInfo) {
	cfg := fm.server.Config()
	partDuration := cfg.LLHLS.PartDuration
	segmentDuration := cfg.SegmentDuration

	if partDuration <= 0 {
		return
	}

	partsPerSegment := int(segmentDuration / partDuration)
	if partsPerSegment <= 0 {
		partsPerSegment = 10
	}

	averagePartSize := fileInfo.Size() / int64(partsPerSegment)
	if averagePartSize <= 0 {
		averagePartSize = 10000
	}

	parts := stream.GetParts(quality)
	existingParts := 0
	for _, p := range parts {
		if p.SegmentNum == segmentNum {
			existingParts++
		}
	}

	if existingParts >= partsPerSegment {
		return
	}

	filePath := filepath.Join(
		fm.server.Config().OutputDir,
		stream.StreamKey(),
		quality,
		fmt.Sprintf("segment_%03d.ts", segmentNum),
	)

	fileSize := fileInfo.Size()
	estimatedPartCount := int(fileSize / averagePartSize)
	if estimatedPartCount < 1 {
		estimatedPartCount = 1
	}

	for i := existingParts; i < estimatedPartCount; i++ {
		start := int64(i) * averagePartSize
		end := start + averagePartSize
		if end > fileSize {
			end = fileSize
		}

		part := &Part{
			Number:         i,
			SegmentNum:     segmentNum,
			Duration:       partDuration,
			Size:           end - start,
			Path:           filePath,
			CreatedAt:      fileInfo.ModTime(),
			ByteRangeStart: start,
			ByteRangeEnd:   end,
		}
		stream.AddPart(quality, part)
	}
}

type limitedReadCloser struct {
	io.Reader
	io.Closer
}
