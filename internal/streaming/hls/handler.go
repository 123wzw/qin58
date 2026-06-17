package hls

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
)

type Handler struct {
	server           *HLSServer
	segmentManager   *SegmentManager
	playlistGen      *PlaylistGenerator
	logger           *zap.Logger
	segmentRegex     *regexp.Regexp
}

const (
	cacheControlMaster = "public, max-age=1"
	cacheControlPlaylist = "public, max-age=1, must-revalidate"
	cacheControlSegment = "public, max-age=3600, immutable"
)

func NewHandler(server *HLSServer) *Handler {
	h := &Handler{
		server:       server,
		playlistGen:  NewPlaylistGenerator(server.Config()),
		logger:       server.logger,
		segmentRegex: regexp.MustCompile(`^segment_(\d+)\.ts$`),
	}

	h.segmentManager = NewSegmentManager(server, server.Config(), server.logger)
	h.segmentManager.Start()

	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.setCORSHeaders(w)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/hls/")
	path = strings.TrimPrefix(path, "/")
	parts := strings.Split(path, "/")

	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}

	streamKey := parts[0]
	stream, exists := h.server.GetStream(streamKey)
	if !exists {
		http.NotFound(w, r)
		return
	}

	if parts[1] == "master.m3u8" {
		h.handleMasterPlaylist(w, r, stream)
		return
	}

	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}

	quality := parts[1]
	filename := parts[2]

	if filename == "index.m3u8" {
		h.handleMediaPlaylist(w, r, stream, quality)
		return
	}

	if h.segmentRegex.MatchString(filename) {
		h.handleSegment(w, r, stream, quality, filename)
		return
	}

	http.NotFound(w, r)
}

func (h *Handler) handleMasterPlaylist(w http.ResponseWriter, r *http.Request, stream *Stream) {
	stream.IncrementViewer()
	defer stream.DecrementViewer()

	cacheKey := "master"
	if cached, ok := stream.GetPlaylistCache(cacheKey); ok {
		if etag := r.Header.Get("If-None-Match"); etag == cached.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", cacheControlMaster)
		w.Header().Set("ETag", cached.ETag)
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, ETag")
		w.Header().Set("X-HLS-Cache", "HIT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(cached.Content))
		return
	}

	content := h.playlistGen.GenerateMasterPlaylist(stream)
	etag := fmt.Sprintf("W/\"%d-%d\"", len(content), time.Now().UnixNano())
	stream.SetPlaylistCache(cacheKey, content, etag)

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", cacheControlMaster)
	w.Header().Set("ETag", etag)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, ETag")
	w.Header().Set("X-HLS-Cache", "MISS")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))

	h.logger.Debug("Master playlist served",
		zap.String("stream_key", stream.StreamKey()),
		zap.String("remote_addr", r.RemoteAddr),
	)
}

func (h *Handler) handleMediaPlaylist(w http.ResponseWriter, r *http.Request, stream *Stream, quality string) {
	validQuality := false
	for _, q := range stream.Qualities() {
		if q.Name == quality {
			validQuality = true
			break
		}
	}

	if !validQuality {
		http.NotFound(w, r)
		return
	}

	lowLatency := r.URL.Query().Get("ll") == "1" || r.URL.Query().Get("low_latency") == "true"

	var cacheKey string
	if lowLatency && h.server.Config().LLHLS.Enabled {
		cacheKey = "ll/" + quality
	} else {
		cacheKey = quality
	}

	if cached, ok := stream.GetPlaylistCache(cacheKey); ok {
		if etag := r.Header.Get("If-None-Match"); etag == cached.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", cacheControlPlaylist)
		w.Header().Set("ETag", cached.ETag)
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, ETag, X-HLS-Cache")
		w.Header().Set("X-HLS-Cache", "HIT")
		if h.server.Config().LLHLS.Enabled {
			w.Header().Set("X-LL-HLS", "enabled")
			w.Header().Set("X-Part-Target", fmt.Sprintf("%.3f", h.server.Config().LLHLS.PartDuration))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(cached.Content))
		return
	}

	var content string
	if lowLatency && h.server.Config().LLHLS.Enabled {
		content = h.playlistGen.GenerateLLHLSPlaylist(stream, quality, true)
	} else {
		if cached, cacheTime, ok := h.playlistGen.GenerateCachedPlaylist(stream, quality); ok {
			w.Header().Set("X-HLS-Cache", "HIT")
			w.Header().Set("X-Cache-Time", cacheTime.Format(time.RFC3339))
			content = cached
		} else {
			content = h.playlistGen.GenerateMediaPlaylist(stream, quality)
		}
	}

	etag := fmt.Sprintf("W/\"%d-%d\"", len(content), time.Now().UnixNano())
	stream.SetPlaylistCache(cacheKey, content, etag)

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", cacheControlPlaylist)
	w.Header().Set("ETag", etag)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, ETag, X-HLS-Cache")
	w.Header().Set("X-HLS-Cache", "MISS")

	if h.server.Config().LLHLS.Enabled {
		w.Header().Set("X-LL-HLS", "enabled")
		w.Header().Set("X-Part-Target", fmt.Sprintf("%.3f", h.server.Config().LLHLS.PartDuration))
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))

	h.logger.Debug("Media playlist served",
		zap.String("stream_key", stream.StreamKey()),
		zap.String("quality", quality),
		zap.Bool("low_latency", lowLatency),
		zap.String("remote_addr", r.RemoteAddr),
	)
}

func (h *Handler) handleSegment(w http.ResponseWriter, r *http.Request, stream *Stream, quality, filename string) {
	matches := h.segmentRegex.FindStringSubmatch(filename)
	if len(matches) != 2 {
		http.NotFound(w, r)
		return
	}

	segmentNum, err := strconv.Atoi(matches[1])
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if !h.segmentManager.SegmentExists(stream.StreamKey(), quality, segmentNum) {
		http.NotFound(w, r)
		return
	}

	rangeHeader := r.Header.Get("Range")
	if rangeHeader != "" {
		h.handleSegmentRange(w, r, stream, quality, segmentNum, rangeHeader)
		return
	}

	reader, size, err := h.segmentManager.ReadSegment(stream.StreamKey(), quality, segmentNum)
	if err != nil {
		h.logger.Error("Failed to read segment",
			zap.String("stream_key", stream.StreamKey()),
			zap.String("quality", quality),
			zap.Int("segment", segmentNum),
			zap.Error(err),
		)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer reader.Close()

	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", cacheControlSegment)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range")
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(http.StatusOK)

	_, _ = io.Copy(w, reader)

	h.logger.Debug("Segment served",
		zap.String("stream_key", stream.StreamKey()),
		zap.String("quality", quality),
		zap.Int("segment", segmentNum),
		zap.Int64("size", size),
		zap.String("remote_addr", r.RemoteAddr),
	)
}

func (h *Handler) handleSegmentRange(w http.ResponseWriter, r *http.Request, stream *Stream, quality string, segmentNum int, rangeHeader string) {
	fileSize, err := h.segmentManager.GetSegmentSize(stream.StreamKey(), quality, segmentNum)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	start, end, ok := parseRangeHeader(rangeHeader, fileSize)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fileSize))
		http.Error(w, "Range Not Satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return
	}

	length := end - start + 1
	reader, _, err := h.segmentManager.ReadSegmentRange(stream.StreamKey(), quality, segmentNum, start, length)
	if err != nil {
		h.logger.Error("Failed to read segment range",
			zap.String("stream_key", stream.StreamKey()),
			zap.String("quality", quality),
			zap.Int("segment", segmentNum),
			zap.Int64("start", start),
			zap.Int64("end", end),
			zap.Error(err),
		)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer reader.Close()

	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, fileSize))
	w.Header().Set("Cache-Control", cacheControlSegment)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range")
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(http.StatusPartialContent)

	_, _ = io.Copy(w, reader)

	h.logger.Debug("Segment range served",
		zap.String("stream_key", stream.StreamKey()),
		zap.String("quality", quality),
		zap.Int("segment", segmentNum),
		zap.Int64("start", start),
		zap.Int64("end", end),
		zap.Int64("size", length),
		zap.String("remote_addr", r.RemoteAddr),
	)
}

func (h *Handler) setCORSHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, Range, Accept, Accept-Encoding, Accept-Language")
	w.Header().Set("Access-Control-Max-Age", "86400")
}

func parseRangeHeader(rangeHeader string, fileSize int64) (start, end int64, ok bool) {
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		return 0, 0, false
	}

	rangeSpec := strings.TrimPrefix(rangeHeader, "bytes=")
	parts := strings.Split(rangeSpec, "-")
	if len(parts) != 2 {
		return 0, 0, false
	}

	if parts[0] == "" {
		suffixLength, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || suffixLength <= 0 {
			return 0, 0, false
		}
		start = fileSize - suffixLength
		if start < 0 {
			start = 0
		}
		end = fileSize - 1
		return start, end, true
	}

	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= fileSize {
		return 0, 0, false
	}

	if parts[1] == "" {
		end = fileSize - 1
	} else {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start || end >= fileSize {
			return 0, 0, false
		}
	}

	return start, end, true
}

func RegisterRoutes(mux *http.ServeMux, server *HLSServer) {
	handler := NewHandler(server)
	mux.Handle("/hls/", handler)
}

func RegisterGinRoutes(router interface{}, server *HLSServer) {
	h := NewHandler(server)

	if gin, ok := router.(interface {
		GET(string, ...interface{})
		OPTIONS(string, ...interface{})
	}); ok {
		gin.GET("/hls/*path", func(c interface{}) {
			if gc, ok := c.(interface {
				Writer() http.ResponseWriter
				Request() *http.Request
			}); ok {
				h.ServeHTTP(gc.Writer(), gc.Request())
			}
		})
		gin.OPTIONS("/hls/*path", func(c interface{}) {
			if gc, ok := c.(interface {
				Writer() http.ResponseWriter
				Request() *http.Request
			}); ok {
				h.ServeHTTP(gc.Writer(), gc.Request())
			}
		})
	}
}

func (h *Handler) SegmentManager() *SegmentManager {
	return h.segmentManager
}

func (h *Handler) PlaylistGenerator() *PlaylistGenerator {
	return h.playlistGen
}
