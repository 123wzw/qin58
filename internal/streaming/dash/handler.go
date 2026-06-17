package dash

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type Handler struct {
	server *DASHServer
}

func NewHandler(server *DASHServer) *Handler {
	return &Handler{
		server: server,
	}
}

func (h *Handler) HandleManifest(c *gin.Context) {
	streamKey := c.Param("streamKey")

	logger.Debug("请求DASH manifest",
		zap.String("stream_key", streamKey),
		zap.String("user_agent", c.Request.UserAgent()),
	)

	session, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	manifestPath := session.ManifestPath
	info, err := os.Stat(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			h.handleError(c, http.StatusNotFound, "manifest not generated yet")
			return
		}
		h.handleError(c, http.StatusInternalServerError, "failed to access manifest")
		return
	}

	c.Header("Content-Type", "application/dash+xml")
	c.Header("Content-Length", fmt.Sprintf("%d", info.Size()))
	c.Header("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d, must-revalidate", h.server.config.MaxAgeManifest))
	c.Header("ETag", generateETag(info))
	c.Header("Accept-Ranges", "bytes")

	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}

	if checkETag(c, info) {
		c.Status(http.StatusNotModified)
		return
	}

	http.ServeFile(c.Writer, c.Request, manifestPath)
}

func (h *Handler) HandleSegment(c *gin.Context) {
	streamKey := c.Param("streamKey")
	segment := c.Param("segment")

	logger.Debug("请求DASH segment",
		zap.String("stream_key", streamKey),
		zap.String("segment", segment),
	)

	session, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	if !isValidSegmentName(segment) {
		h.handleError(c, http.StatusBadRequest, "invalid segment name")
		return
	}

	segmentPath := filepath.Join(session.BasePath, segment)
	info, err := os.Stat(segmentPath)
	if err != nil {
		if os.IsNotExist(err) {
			h.handleError(c, http.StatusNotFound, "segment not found")
			return
		}
		h.handleError(c, http.StatusInternalServerError, "failed to access segment")
		return
	}

	contentType := getSegmentContentType(segment)
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", fmt.Sprintf("%d", info.Size()))
	c.Header("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", h.server.config.MaxAgeSegment))
	c.Header("ETag", generateETag(info))
	c.Header("Accept-Ranges", "bytes")

	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}

	if checkETag(c, info) {
		c.Status(http.StatusNotModified)
		return
	}

	http.ServeFile(c.Writer, c.Request, segmentPath)
}

func (h *Handler) HandleStats(c *gin.Context) {
	stats := h.server.GetStats()
	c.JSON(http.StatusOK, gin.H{
		"active_streams": stats.ActiveStreams,
		"total_requests": stats.TotalRequests,
		"total_bytes":    stats.TotalBytes,
		"streams":        h.server.ListStreams(),
	})
}

func (h *Handler) HandleStreamInfo(c *gin.Context) {
	streamKey := c.Param("streamKey")
	session, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	segments, err := h.listSegments(session.BasePath)
	if err != nil {
		h.handleError(c, http.StatusInternalServerError, "failed to list segments")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"stream_key":  session.StreamKey,
		"created_at":  session.CreatedAt,
		"last_access": session.LastAccess,
		"base_path":   session.BasePath,
		"segments":    segments,
	})
}

func (h *Handler) listSegments(basePath string) ([]gin.H, error) {
	files, err := os.ReadDir(basePath)
	if err != nil {
		return nil, err
	}

	segments := make([]gin.H, 0)
	for _, file := range files {
		if file.IsDir() {
			continue
		}

		info, err := file.Info()
		if err != nil {
			continue
		}

		segments = append(segments, gin.H{
			"name":    file.Name(),
			"size":    info.Size(),
			"modtime": info.ModTime(),
			"type":    getSegmentContentType(file.Name()),
		})
	}

	return segments, nil
}

func (h *Handler) handleError(c *gin.Context, code int, message string) {
	logger.Warn("DASH请求错误",
		zap.Int("status_code", code),
		zap.String("error", message),
		zap.String("path", c.Request.URL.Path),
	)
	c.JSON(code, gin.H{
		"error":   message,
		"code":    code,
		"path":    c.Request.URL.Path,
		"success": false,
	})
}

func isValidSegmentName(name string) bool {
	if name == "manifest.mpd" {
		return false
	}

	if strings.HasPrefix(name, "init-stream") && strings.HasSuffix(name, ".m4s") {
		return true
	}

	if strings.HasPrefix(name, "chunk-stream") && strings.HasSuffix(name, ".m4s") {
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(name, "chunk-stream"), ".m4s"), "-")
		if len(parts) >= 2 {
			if _, err := strconv.Atoi(parts[0]); err == nil {
				return true
			}
		}
	}

	return false
}

func getSegmentContentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".mpd"):
		return "application/dash+xml"
	case strings.HasSuffix(name, ".m4s"):
		return "video/iso.segment"
	case strings.HasSuffix(name, ".mp4"):
		return "video/mp4"
	case strings.HasSuffix(name, ".m4v"):
		return "video/mp4"
	case strings.HasSuffix(name, ".m4a"):
		return "audio/mp4"
	default:
		return "application/octet-stream"
	}
}

func generateETag(info os.FileInfo) string {
	return fmt.Sprintf("\"%d-%d\"", info.ModTime().UnixNano(), info.Size())
}

func checkETag(c *gin.Context, info os.FileInfo) bool {
	ifNoneMatch := c.GetHeader("If-None-Match")
	if ifNoneMatch != "" {
		etag := generateETag(info)
		if ifNoneMatch == etag || ifNoneMatch == "*" {
			return true
		}
	}

	ifModifiedSince := c.GetHeader("If-Modified-Since")
	if ifModifiedSince != "" {
		if t, err := http.ParseTime(ifModifiedSince); err == nil {
			if !info.ModTime().After(t) {
				return true
			}
		}
	}

	return false
}

func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin, Range, Accept-Encoding")
		c.Header("Access-Control-Expose-Headers", "Content-Length, Content-Range, ETag, Last-Modified")
		c.Header("Access-Control-Max-Age", "86400")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

func CacheMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("X-Frame-Options", "SAMEORIGIN")
		}
		c.Next()
	}
}

func RegisterRoutes(router *gin.Engine, server *DASHServer, basePath string) {
	handler := NewHandler(server)

	dashGroup := router.Group(basePath)
	dashGroup.Use(CORSMiddleware(), CacheMiddleware())
	{
		dashGroup.GET("/:streamKey/manifest.mpd", handler.HandleManifest)
		dashGroup.HEAD("/:streamKey/manifest.mpd", handler.HandleManifest)
		dashGroup.GET("/:streamKey/:segment", handler.HandleSegment)
		dashGroup.HEAD("/:streamKey/:segment", handler.HandleSegment)
		dashGroup.GET("/:streamKey/info", handler.HandleStreamInfo)
		dashGroup.GET("/stats", handler.HandleStats)
	}

	logger.Info("DASH HTTP处理器路由已注册", zap.String("base_path", basePath))
}

func ParseRangeHeader(c *gin.Context, fileSize int64) (int64, int64, error) {
	rangeHeader := c.GetHeader("Range")
	if rangeHeader == "" {
		return 0, fileSize - 1, nil
	}

	rangeHeader = strings.TrimSpace(rangeHeader)
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		return 0, 0, fmt.Errorf("invalid range format")
	}

	rangeSpec := strings.TrimPrefix(rangeHeader, "bytes=")
	parts := strings.Split(rangeSpec, "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid range format")
	}

	var start, end int64
	var err error

	if parts[0] != "" {
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range start")
		}
	} else {
		suffixLength, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid suffix length")
		}
		start = fileSize - suffixLength
		end = fileSize - 1
	}

	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range end")
		}
	} else {
		end = fileSize - 1
	}

	if start > end || start < 0 || end >= fileSize {
		return 0, 0, fmt.Errorf("range out of bounds")
	}

	return start, end, nil
}

func ServeFileWithRange(c *gin.Context, filePath string) {
	info, err := os.Stat(filePath)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}

	start, end, err := ParseRangeHeader(c, info.Size())
	if err != nil {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", info.Size()))
		c.Status(http.StatusRequestedRangeNotSatisfiable)
		return
	}

	if start > 0 || end < info.Size()-1 {
		c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, info.Size()))
		c.Status(http.StatusPartialContent)
	}

	file, err := os.Open(filePath)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	defer file.Close()

	_, _ = file.Seek(start, 0)
	http.ServeContent(c.Writer, c.Request, filepath.Base(filePath), info.ModTime(), file)
}
