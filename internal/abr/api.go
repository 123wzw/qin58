package abr

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

// APIHandler ABR API处理器
type APIHandler struct {
	controller *ABRController
}

// NewAPIHandler 创建新的API处理器
func NewAPIHandler(controller *ABRController) *APIHandler {
	return &APIHandler{
		controller: controller,
	}
}

// BandwidthReportRequest 带宽上报请求
type BandwidthReportRequest struct {
	ViewerID    string  `json:"viewer_id" binding:"required"`
	RoomID      string  `json:"room_id" binding:"required"`
	Bytes       int64   `json:"bytes" binding:"required,min=1"`
	DurationMs  int64   `json:"duration_ms" binding:"required,min=1"`
	BufferLevel float64 `json:"buffer_level"`
}

// BandwidthReportResponse 带宽上报响应
type BandwidthReportResponse struct {
	Success          bool   `json:"success"`
	BandwidthEstimate int64  `json:"bandwidth_estimate_bps"`
	CurrentQuality   string `json:"current_quality"`
	SuggestedQuality string `json:"suggested_quality,omitempty"`
	Message          string `json:"message,omitempty"`
}

// ReportBandwidth 客户端带宽上报API
// @Summary 上报带宽数据
// @Description 客户端上报下载数据量和耗时用于带宽估计
// @Tags ABR
// @Accept json
// @Produce json
// @Param request body BandwidthReportRequest true "带宽数据"
// @Success 200 {object} BandwidthReportResponse
// @Router /api/v1/abr/bandwidth [post]
func (h *APIHandler) ReportBandwidth(c *gin.Context) {
	var req BandwidthReportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request: " + err.Error(),
		})
		return
	}

	ctx := c.Request.Context()

	var err error
	if req.BufferLevel > 0 {
		err = h.controller.ReportBufferAndBandwidth(ctx, req.ViewerID, req.RoomID,
			req.BufferLevel, req.Bytes, req.DurationMs)
	} else {
		err = h.controller.ReportBandwidth(ctx, req.ViewerID, req.RoomID, req.Bytes, req.DurationMs)
	}

	if err != nil {
		logger.Error("带宽上报失败",
			zap.Error(err),
			zap.String("viewer_id", req.ViewerID),
			zap.String("room_id", req.RoomID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to process bandwidth report",
		})
		return
	}

	state, _ := h.controller.GetUserState(req.ViewerID, req.RoomID)

	resp := BandwidthReportResponse{
		Success:          true,
		BandwidthEstimate: state.GetBandwidthEstimate(),
		CurrentQuality:   state.GetCurrentQuality().Name,
	}

	decision, err := h.controller.MakeSwitchDecision(ctx, req.ViewerID, req.RoomID)
	if err == nil && decision.ShouldSwitch {
		resp.SuggestedQuality = decision.ToQuality.Name
		resp.Message = "quality switch suggested"
	}

	c.JSON(http.StatusOK, resp)
}

// DecisionRequest 切换决策请求
type DecisionRequest struct {
	ViewerID string `json:"viewer_id" binding:"required"`
	RoomID   string `json:"room_id" binding:"required"`
}

// DecisionResponse 切换决策响应
type DecisionResponse struct {
	ShouldSwitch   bool   `json:"should_switch"`
	FromQuality    string `json:"from_quality"`
	ToQuality      string `json:"to_quality,omitempty"`
	Reason         string `json:"reason,omitempty"`
	BandwidthBps   int64  `json:"bandwidth_bps"`
	BufferLevel    float64 `json:"buffer_level"`
}

// GetDecision 获取码率切换决策
// @Summary 获取码率切换决策
// @Description 根据当前带宽和缓冲区状态获取码率切换建议
// @Tags ABR
// @Accept json
// @Produce json
// @Param viewer_id query string true "观看者ID"
// @Param room_id query string true "房间ID"
// @Success 200 {object} DecisionResponse
// @Router /api/v1/abr/decision [get]
func (h *APIHandler) GetDecision(c *gin.Context) {
	viewerID := c.Query("viewer_id")
	roomID := c.Query("room_id")

	if viewerID == "" || roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "viewer_id and room_id are required",
		})
		return
	}

	ctx := c.Request.Context()
	decision, err := h.controller.MakeSwitchDecision(ctx, viewerID, roomID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": err.Error(),
		})
		return
	}

	resp := DecisionResponse{
		ShouldSwitch: decision.ShouldSwitch,
		FromQuality:  decision.FromQuality.Name,
		Reason:       decision.Reason,
		BandwidthBps: decision.BandwidthBps,
		BufferLevel:  decision.BufferLevel,
	}

	if decision.ShouldSwitch {
		resp.ToQuality = decision.ToQuality.Name
	}

	c.JSON(http.StatusOK, resp)
}

// ExecuteSwitchRequest 执行切换请求
type ExecuteSwitchRequest struct {
	ViewerID    string  `json:"viewer_id" binding:"required"`
	RoomID      string  `json:"room_id" binding:"required"`
	SessionID   *int64  `json:"session_id"`
}

// ExecuteSwitch 执行码率切换
// @Summary 执行码率切换
// @Description 执行码率切换并记录到数据库
// @Tags ABR
// @Accept json
// @Produce json
// @Param request body ExecuteSwitchRequest true "切换参数"
// @Success 200 {object} DecisionResponse
// @Router /api/v1/abr/switch [post]
func (h *APIHandler) ExecuteSwitch(c *gin.Context) {
	var req ExecuteSwitchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request: " + err.Error(),
		})
		return
	}

	ctx := c.Request.Context()
	decision, err := h.controller.ExecuteSwitch(ctx, req.ViewerID, req.RoomID, req.SessionID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	resp := DecisionResponse{
		ShouldSwitch: decision.ShouldSwitch,
		FromQuality:  decision.FromQuality.Name,
		Reason:       decision.Reason,
		BandwidthBps: decision.BandwidthBps,
		BufferLevel:  decision.BufferLevel,
	}

	if decision.ShouldSwitch {
		resp.ToQuality = decision.ToQuality.Name
	}

	c.JSON(http.StatusOK, resp)
}

// GetQualityLevels 获取质量等级列表
// @Summary 获取可用质量等级
// @Description 获取所有支持的视频质量等级
// @Tags ABR
// @Produce json
// @Success 200 {array} QualityLevel
// @Router /api/v1/abr/quality-levels [get]
func (h *APIHandler) GetQualityLevels(c *gin.Context) {
	levels := h.controller.GetQualityLevels()
	c.JSON(http.StatusOK, levels)
}

// GetUserState 获取用户ABR状态
// @Summary 获取用户ABR状态
// @Description 获取指定用户的ABR状态信息
// @Tags ABR
// @Produce json
// @Param viewer_id query string true "观看者ID"
// @Param room_id query string true "房间ID"
// @Success 200 {object} UserState
// @Router /api/v1/abr/state [get]
func (h *APIHandler) GetUserState(c *gin.Context) {
	viewerID := c.Query("viewer_id")
	roomID := c.Query("room_id")

	if viewerID == "" || roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "viewer_id and room_id are required",
		})
		return
	}

	state, exists := h.controller.GetUserState(viewerID, roomID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "user state not found",
		})
		return
	}

	c.JSON(http.StatusOK, state.GetState())
}

// ListUserStates 获取所有用户状态
// @Summary 获取所有用户ABR状态
// @Description 获取所有在线用户的ABR状态
// @Tags ABR
// @Produce json
// @Param room_id query string false "房间ID（可选）"
// @Success 200 {array} UserState
// @Router /api/v1/abr/states [get]
func (h *APIHandler) ListUserStates(c *gin.Context) {
	roomID := c.Query("room_id")

	var states []UserState
	if roomID != "" {
		states = h.controller.GetRoomUserStates(roomID)
	} else {
		states = h.controller.ListUserStates()
	}

	c.JSON(http.StatusOK, states)
}

// GetSwitchLogs 获取切换日志
// @Summary 获取码率切换日志
// @Description 获取码率切换历史记录
// @Tags ABR
// @Produce json
// @Param room_id query string false "房间ID"
// @Param viewer_id query string false "观看者ID"
// @Param limit query int false "数量限制，默认20"
// @Param offset query int false "偏移量，默认0"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/abr/switch-logs [get]
func (h *APIHandler) GetSwitchLogs(c *gin.Context) {
	roomID := c.Query("room_id")
	viewerID := c.Query("viewer_id")

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	if limit <= 0 || limit > 100 {
		limit = 20
	}

	repo := NewRepository()
	logs, err := repo.GetSwitchLogs(c.Request.Context(), roomID, viewerID, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to get switch logs: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"logs":   logs,
		"total":  len(logs),
		"limit":  limit,
		"offset": offset,
	})
}

// GetBandwidthStats 获取带宽统计
// @Summary 获取带宽统计信息
// @Description 获取用户的带宽统计数据
// @Tags ABR
// @Produce json
// @Param viewer_id query string true "观看者ID"
// @Param room_id query string true "房间ID"
// @Success 200 {object} BandwidthStats
// @Router /api/v1/abr/bandwidth-stats [get]
func (h *APIHandler) GetBandwidthStats(c *gin.Context) {
	viewerID := c.Query("viewer_id")
	roomID := c.Query("room_id")

	if viewerID == "" || roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "viewer_id and room_id are required",
		})
		return
	}

	state, exists := h.controller.GetUserState(viewerID, roomID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "user state not found",
		})
		return
	}

	stats := state.GetBandwidthStats()
	c.JSON(http.StatusOK, stats)
}

// RegisterRoutes 注册ABR路由
func (h *APIHandler) RegisterRoutes(r *gin.RouterGroup) {
	abr := r.Group("/abr")
	{
		abr.POST("/bandwidth", h.ReportBandwidth)
		abr.GET("/decision", h.GetDecision)
		abr.POST("/switch", h.ExecuteSwitch)
		abr.GET("/quality-levels", h.GetQualityLevels)
		abr.GET("/state", h.GetUserState)
		abr.GET("/states", h.ListUserStates)
		abr.GET("/switch-logs", h.GetSwitchLogs)
		abr.GET("/bandwidth-stats", h.GetBandwidthStats)
	}
}
