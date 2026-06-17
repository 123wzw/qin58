package stats

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/middleware"
)

type StatsHandler struct {
	service *StatsService
}

func NewStatsHandler(service *StatsService) *StatsHandler {
	return &StatsHandler{
		service: service,
	}
}

func (h *StatsHandler) RegisterRoutes(r *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	stats := r.Group("/stats")
	stats.Use(authMiddleware)
	{
		stats.GET("/overview", h.GetOverviewStats)
		stats.GET("/quality-switches", h.GetQualitySwitches)

		roomStats := stats.Group("/rooms/:roomId")
		{
			roomStats.GET("/current", h.GetCurrentStats)
			roomStats.GET("/daily", h.GetDailyStats)
			roomStats.GET("/viewers", h.GetCurrentViewers)
		}

		view := stats.Group("/view")
		{
			view.POST("/join", h.ViewerJoin)
			view.POST("/heartbeat", h.ViewerHeartbeat)
			view.POST("/leave", h.ViewerLeave)
		}
	}
}

func (h *StatsHandler) GetCurrentStats(c *gin.Context) {
	roomID := c.Param("roomId")

	stats, err := h.service.GetCurrentStats(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("获取当前直播统计失败",
			zap.String("room_id", roomID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var liveDuration int64
	if !stats.StartedAt.IsZero() {
		liveDuration = int64(time.Since(stats.StartedAt).Seconds())
	}

	c.JSON(http.StatusOK, gin.H{
		"viewer_count":   stats.ViewerCount,
		"peak_viewers":   stats.PeakViewers,
		"total_duration": stats.TotalDuration,
		"avg_watch_time": stats.AvgWatchTime,
		"live_duration":  liveDuration,
		"active_session": stats.ActiveSession,
		"started_at":     stats.StartedAt,
		"resolution":     stats.Resolution,
		"bitrate":        stats.Bitrate,
	})
}

func (h *StatsHandler) GetDailyStats(c *gin.Context) {
	roomID := c.Param("roomId")
	days := parseInt(c.Query("days"), 7)

	stats, err := h.service.GetDailyStats(c.Request.Context(), roomID, days)
	if err != nil {
		logger.Error("获取日统计失败",
			zap.String("room_id", roomID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"daily_stats": stats,
		"days":        days,
	})
}

func (h *StatsHandler) GetCurrentViewers(c *gin.Context) {
	roomID := c.Param("roomId")
	page := parseInt(c.Query("page"), 1)
	pageSize := parseInt(c.Query("page_size"), 20)

	viewers, total, err := h.service.GetCurrentViewers(c.Request.Context(), roomID, page, pageSize)
	if err != nil {
		logger.Error("获取当前观看者列表失败",
			zap.String("room_id", roomID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"viewers": viewers,
		"pagination": gin.H{
			"page":       page,
			"page_size":  pageSize,
			"total":      total,
			"total_page": (total + int64(pageSize) - 1) / int64(pageSize),
		},
	})
}

func (h *StatsHandler) GetQualitySwitches(c *gin.Context) {
	query := QualitySwitchQuery{
		RoomID:   c.Query("room_id"),
		ViewerID: c.Query("viewer_id"),
		Page:     parseInt(c.Query("page"), 1),
		PageSize: parseInt(c.Query("page_size"), 20),
	}

	logs, total, err := h.service.GetQualitySwitchLogs(c.Request.Context(), query)
	if err != nil {
		logger.Error("获取码率切换日志失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"logs": logs,
		"pagination": gin.H{
			"page":       query.Page,
			"page_size":  query.PageSize,
			"total":      total,
			"total_page": (total + int64(query.PageSize) - 1) / int64(query.PageSize),
		},
	})
}

func (h *StatsHandler) GetOverviewStats(c *gin.Context) {
	stats, err := h.service.GetOverviewStats(c.Request.Context())
	if err != nil {
		logger.Error("获取系统概览统计失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"total_rooms":         stats.TotalRooms,
		"live_rooms":          stats.LiveRooms,
		"total_viewers":       stats.TotalViewers,
		"total_view_duration": stats.TotalViewDuration,
		"today_new_viewers":   stats.TodayNewViewers,
		"today_live_count":    stats.TodayLiveCount,
	})
}

func (h *StatsHandler) ViewerJoin(c *gin.Context) {
	var req JoinViewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误: " + err.Error()})
		return
	}

	if req.ViewerIP == "" {
		req.ViewerIP = middleware.GetRealIP(c)
	}
	if req.UserAgent == "" {
		req.UserAgent = c.Request.UserAgent()
	}

	session, err := h.service.ViewerJoin(c.Request.Context(), &req)
	if err != nil {
		logger.Error("用户加入观看失败",
			zap.String("room_id", req.RoomID),
			zap.String("viewer_id", req.ViewerID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  "加入成功",
		"session":  session,
	})
}

func (h *StatsHandler) ViewerHeartbeat(c *gin.Context) {
	var req HeartbeatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误: " + err.Error()})
		return
	}

	err := h.service.ViewerHeartbeat(c.Request.Context(), &req)
	if err != nil {
		logger.Error("心跳更新失败",
			zap.String("room_id", req.RoomID),
			zap.String("viewer_id", req.ViewerID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "心跳已更新",
	})
}

func (h *StatsHandler) ViewerLeave(c *gin.Context) {
	var req LeaveViewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误: " + err.Error()})
		return
	}

	err := h.service.ViewerLeave(c.Request.Context(), &req)
	if err != nil {
		logger.Error("用户离开观看失败",
			zap.String("room_id", req.RoomID),
			zap.String("viewer_id", req.ViewerID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "已离开",
	})
}

func parseInt(s string, defaultValue int) int {
	if s == "" {
		return defaultValue
	}
	val, err := strconv.Atoi(s)
	if err != nil {
		return defaultValue
	}
	return val
}
