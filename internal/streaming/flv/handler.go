package flv

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type Handler struct {
	server *FLVServer
}

func NewHandler(server *FLVServer) *Handler {
	return &Handler{
		server: server,
	}
}

func (h *Handler) HandleFLV(c *gin.Context) {
	streamKey := c.Param("streamKey")

	logger.Debug("FLV流请求",
		zap.String("stream_key", streamKey),
		zap.String("remote_addr", c.ClientIP()),
		zap.String("user_agent", c.Request.UserAgent()),
	)

	stream, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	c.Writer.Header().Set("Content-Type", "video/x-flv")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Writer.Header().Set("Pragma", "no-cache")
	c.Writer.Header().Set("Expires", "0")
	c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
	c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	c.Writer.Header().Set("Access-Control-Allow-Headers", "Range, Origin")
	c.Writer.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}

	client, err := h.server.AddClient(streamKey, c)
	if err != nil {
		logger.Error("添加FLV客户端失败",
			zap.String("stream_key", streamKey),
			zap.Error(err),
		)
		h.handleError(c, http.StatusServiceUnavailable, "server is full or error occurred")
		return
	}

	logger.Info("FLV客户端已连接",
		zap.String("client_id", client.ID()),
		zap.String("stream_key", streamKey),
		zap.String("remote_addr", c.ClientIP()),
		zap.Int("client_count", stream.ClientCount()),
	)

	<-client.Done()
}

func (h *Handler) HandlePublish(c *gin.Context) {
	streamKey := c.Param("streamKey")

	logger.Debug("FLV流发布请求",
		zap.String("stream_key", streamKey),
		zap.String("remote_addr", c.ClientIP()),
	)

	stream, exists := h.server.GetStream(streamKey)
	if !exists {
		var err error
		stream, err = h.server.CreateStream(streamKey)
		if err != nil {
			h.handleError(c, http.StatusConflict, err.Error())
			return
		}
	}

	flvHeader, err := ParseFLVHeader(c.Request.Body)
	if err != nil {
		logger.Error("解析FLV头失败",
			zap.String("stream_key", streamKey),
			zap.Error(err),
		)
		h.handleError(c, http.StatusBadRequest, "invalid FLV header")
		return
	}

	logger.Info("FLV发布者已连接",
		zap.String("stream_key", streamKey),
		zap.Bool("has_audio", (flvHeader.Flags&0x04) != 0),
		zap.Bool("has_video", (flvHeader.Flags&0x01) != 0),
	)

	stream.hasVideo = (flvHeader.Flags & 0x01) != 0
	stream.hasAudio = (flvHeader.Flags & 0x04) != 0

	buf := make([]byte, 32*1024)
	for {
		select {
		case <-stream.stopChan:
			return
		case <-c.Request.Context().Done():
			return
		default:
		}

		n, err := c.Request.Body.Read(buf)
		if err != nil {
			if err != http.ErrHandlerTimeout && err != http.ErrServerClosed {
				logger.Debug("FLV发布连接结束",
					zap.String("stream_key", streamKey),
					zap.Error(err),
				)
			}
			return
		}

		if n > 0 {
			if err := stream.Publish(buf[:n]); err != nil {
				logger.Warn("处理FLV数据失败",
					zap.String("stream_key", streamKey),
					zap.Error(err),
				)
			}
		}
	}
}

func (h *Handler) HandleStreamStats(c *gin.Context) {
	streamKey := c.Param("streamKey")

	stream, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	stats := stream.Stats()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"stream_key":    stats.StreamKey,
			"client_count": stats.ClientCount,
			"started_at":   stats.StartedAt.Format(time.RFC3339),
			"last_packet":  stats.LastPacket.Format(time.RFC3339),
			"duration":     stats.Duration.Seconds(),
			"total_bytes":  stats.TotalBytes,
			"total_packets": stats.TotalPackets,
			"has_video":    stats.HasVideo,
			"has_audio":    stats.HasAudio,
			"width":        stats.Width,
			"height":       stats.Height,
			"fps":          stats.FPS,
			"gop_count":    stats.GOPCount,
			"gop_size":     stats.GOPSize,
			"clients":      stream.clients.List(),
		},
	})
}

func (h *Handler) HandleServerStats(c *gin.Context) {
	stats := h.server.GetStats()

	streamDetails := make([]gin.H, 0)
	for _, key := range h.server.ListStreams() {
		if stream, ok := h.server.GetStream(key); ok {
			streamStats := stream.Stats()
			streamDetails = append(streamDetails, gin.H{
				"stream_key":   streamStats.StreamKey,
				"client_count": streamStats.ClientCount,
				"duration":     streamStats.Duration.Seconds(),
				"total_bytes":  streamStats.TotalBytes,
				"has_video":    streamStats.HasVideo,
				"has_audio":    streamStats.HasAudio,
			})
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"active_streams": stats.ActiveStreams,
			"total_clients":  stats.TotalClients,
			"total_bytes":    stats.TotalBytes,
			"total_packets":  stats.TotalPackets,
			"streams":        streamDetails,
			"config": gin.H{
				"max_clients":        h.server.config.MaxClients,
				"max_gop_cache":      h.server.config.MaxGOPCache,
				"gop_cache_enabled":  h.server.config.GOPCache,
				"heartbeat_interval": h.server.config.HeartbeatInterval,
				"write_timeout":      h.server.config.WriteTimeout,
				"read_timeout":       h.server.config.ReadTimeout,
			},
		},
	})
}

func (h *Handler) HandleStreamList(c *gin.Context) {
	streams := h.server.ListStreams()

	streamInfos := make([]gin.H, 0, len(streams))
	for _, key := range streams {
		if stream, ok := h.server.GetStream(key); ok {
			stats := stream.Stats()
			streamInfos = append(streamInfos, gin.H{
				"stream_key":   stats.StreamKey,
				"client_count": stats.ClientCount,
				"duration":     stats.Duration.Seconds(),
				"has_video":    stats.HasVideo,
				"has_audio":    stats.HasAudio,
				"started_at":   stats.StartedAt.Format(time.RFC3339),
			})
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    streamInfos,
	})
}

func (h *Handler) HandleKickClient(c *gin.Context) {
	streamKey := c.Param("streamKey")
	clientID := c.Param("clientId")

	stream, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	client, exists := stream.clients.Get(clientID)
	if !exists {
		h.handleError(c, http.StatusNotFound, "client not found")
		return
	}

	client.Close()
	stream.clients.Remove(clientID)

	logger.Info("FLV客户端已被踢出",
		zap.String("client_id", clientID),
		zap.String("stream_key", streamKey),
		zap.String("admin_ip", c.ClientIP()),
	)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "client kicked successfully",
	})
}

func (h *Handler) HandleCloseStream(c *gin.Context) {
	streamKey := c.Param("streamKey")

	_, exists := h.server.GetStream(streamKey)
	if !exists {
		h.handleError(c, http.StatusNotFound, "stream not found")
		return
	}

	h.server.RemoveStream(streamKey)

	logger.Info("FLV流已被管理员关闭",
		zap.String("stream_key", streamKey),
		zap.String("admin_ip", c.ClientIP()),
	)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "stream closed successfully",
	})
}

func (h *Handler) HandleHealth(c *gin.Context) {
	stats := h.server.GetStats()
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"streams": stats.ActiveStreams,
		"clients": stats.TotalClients,
		"time":    time.Now().Unix(),
	})
}

func (h *Handler) handleError(c *gin.Context, code int, message string) {
	logger.Warn("FLV请求错误",
		zap.Int("status_code", code),
		zap.String("error", message),
		zap.String("path", c.Request.URL.Path),
		zap.String("method", c.Request.Method),
	)
	c.JSON(code, gin.H{
		"success": false,
		"error":   message,
		"code":    code,
		"path":    c.Request.URL.Path,
	})
}

func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, Range")
		c.Header("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
		c.Header("Access-Control-Max-Age", "86400")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

func NoCacheMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.Next()
	}
}

func SecurityMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "SAMEORIGIN")
		c.Header("X-XSS-Protection", "1; mode=block")
		c.Next()
	}
}

func RegisterRoutes(router *gin.Engine, server *FLVServer, basePath string) {
	handler := NewHandler(server)

	flvGroup := router.Group(basePath)
	flvGroup.Use(CORSMiddleware(), NoCacheMiddleware(), SecurityMiddleware())
	{
		flvGroup.GET("/:streamKey.flv", handler.HandleFLV)
		flvGroup.OPTIONS("/:streamKey.flv", handler.HandleFLV)
		flvGroup.POST("/:streamKey", handler.HandlePublish)

		flvGroup.GET("/:streamKey/stats", handler.HandleStreamStats)
		flvGroup.DELETE("/:streamKey/clients/:clientId", handler.HandleKickClient)
		flvGroup.DELETE("/:streamKey", handler.HandleCloseStream)

		flvGroup.GET("/stats", handler.HandleServerStats)
		flvGroup.GET("/streams", handler.HandleStreamList)
		flvGroup.GET("/health", handler.HandleHealth)
	}

	logger.Info("FLV HTTP处理器路由已注册", zap.String("base_path", basePath))
}

func ParseIntParam(c *gin.Context, name string, defaultValue int) int {
	value := c.Query(name)
	if value == "" {
		return defaultValue
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		return defaultValue
	}

	return parsed
}

func ParseBoolParam(c *gin.Context, name string, defaultValue bool) bool {
	value := c.Query(name)
	if value == "" {
		return defaultValue
	}

	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return defaultValue
	}

	return parsed
}
