package recording

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// APIHandler 录制API处理器
type APIHandler struct {
	service *RecordingService
}

// NewAPIHandler 创建新的API处理器
func NewAPIHandler(service *RecordingService) *APIHandler {
	return &APIHandler{
		service: service,
	}
}

// StartRecordingRequest 开始录制请求
type StartRecordingRequest struct {
	RoomID    string `json:"room_id" binding:"required"`
	SessionID string `json:"session_id"`
	StreamKey string `json:"stream_key"`
	Title     string `json:"title"`
}

// RecordingResponse 录制响应
type RecordingResponse struct {
	Success     bool              `json:"success"`
	Recording   *models.Recording `json:"recording,omitempty"`
	Message     string            `json:"message,omitempty"`
}

// StartRecording 开始录制
// @Summary 开始录制
// @Description 开始直播流录制
// @Tags 录制
// @Accept json
// @Produce json
// @Param request body StartRecordingRequest true "录制参数"
// @Success 200 {object} RecordingResponse
// @Router /api/v1/recording/start [post]
func (h *APIHandler) StartRecording(c *gin.Context) {
	var req StartRecordingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request: " + err.Error(),
		})
		return
	}

	ctx := c.Request.Context()

	recording, err := h.service.StartRecording(ctx, req.RoomID, req.SessionID, req.StreamKey, req.Title)
	if err != nil {
		logger.Error("开始录制失败",
			zap.Error(err),
			zap.String("room_id", req.RoomID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to start recording: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, RecordingResponse{
		Success:   true,
		Recording: recording,
		Message:   "recording started",
	})
}

// StopRecordingRequest 停止录制请求
type StopRecordingRequest struct {
	RoomID string `json:"room_id" binding:"required"`
}

// StopRecording 停止录制
// @Summary 停止录制
// @Description 停止直播流录制并触发上传
// @Tags 录制
// @Accept json
// @Produce json
// @Param request body StopRecordingRequest true "房间ID"
// @Success 200 {object} RecordingResponse
// @Router /api/v1/recording/stop [post]
func (h *APIHandler) StopRecording(c *gin.Context) {
	var req StopRecordingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request: " + err.Error(),
		})
		return
	}

	ctx := c.Request.Context()

	recording, err := h.service.StopRecording(ctx, req.RoomID)
	if err != nil {
		logger.Error("停止录制失败",
			zap.Error(err),
			zap.String("room_id", req.RoomID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to stop recording: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, RecordingResponse{
		Success:   true,
		Recording: recording,
		Message:   "recording stopped, uploading in progress",
	})
}

// GetRecording 获取录制信息
// @Summary 获取录制信息
// @Description 根据ID获取录制详情
// @Tags 录制
// @Produce json
// @Param id path string true "录制ID"
// @Success 200 {object} RecordingResponse
// @Router /api/v1/recording/{id} [get]
func (h *APIHandler) GetRecording(c *gin.Context) {
	recordingID := c.Param("id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "recording id is required",
		})
		return
	}

	ctx := c.Request.Context()

	recording, err := h.service.GetRecording(ctx, recordingID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "recording not found: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, RecordingResponse{
		Success:   true,
		Recording: recording,
	})
}

// ListRecordings 获取录制列表
// @Summary 获取录制列表
// @Description 获取房间的录制列表
// @Tags 录制
// @Produce json
// @Param room_id query string true "房间ID"
// @Param status query string false "状态过滤"
// @Param limit query int false "数量限制，默认20"
// @Param offset query int false "偏移量，默认0"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/recording/list [get]
func (h *APIHandler) ListRecordings(c *gin.Context) {
	roomID := c.Query("room_id")
	if roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "room_id is required",
		})
		return
	}

	status := c.Query("status")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	if limit <= 0 || limit > 100 {
		limit = 20
	}

	ctx := c.Request.Context()

	recordings, total, err := h.service.GetRecordings(ctx, roomID, status, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to get recordings: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"recordings": recordings,
		"total":      total,
		"limit":      limit,
		"offset":     offset,
	})
}

// GetUploadProgressResponse 上传进度响应
type GetUploadProgressResponse struct {
	Success    bool            `json:"success"`
	Progress   *UploadProgress `json:"progress,omitempty"`
	IsUploading bool           `json:"is_uploading"`
	Message    string          `json:"message,omitempty"`
}

// GetUploadProgress 获取上传进度
// @Summary 获取上传进度
// @Description 获取录制文件的上传进度
// @Tags 录制
// @Produce json
// @Param id path string true "录制ID"
// @Success 200 {object} GetUploadProgressResponse
// @Router /api/v1/recording/{id}/upload-progress [get]
func (h *APIHandler) GetUploadProgress(c *gin.Context) {
	recordingID := c.Param("id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "recording id is required",
		})
		return
	}

	progress, exists := h.service.GetUploadProgress(recordingID)
	if !exists {
		ctx := c.Request.Context()
		recording, err := h.service.GetRecording(ctx, recordingID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "recording not found",
			})
			return
		}

		if recording.Status == models.RecordingStatusReady {
			c.JSON(http.StatusOK, GetUploadProgressResponse{
				Success:     true,
				IsUploading: false,
				Message:     "upload completed",
			})
			return
		}

		if recording.Status == models.RecordingStatusFailed {
			c.JSON(http.StatusOK, GetUploadProgressResponse{
				Success:     true,
				IsUploading: false,
				Message:     "upload failed",
			})
			return
		}

		c.JSON(http.StatusOK, GetUploadProgressResponse{
			Success:     true,
			IsUploading: true,
			Message:     "upload in progress",
		})
		return
	}

	c.JSON(http.StatusOK, GetUploadProgressResponse{
		Success:     true,
		Progress:    progress,
		IsUploading: true,
	})
}

// PlayURLResponse 播放URL响应
type PlayURLResponse struct {
	Success   bool   `json:"success"`
	PlayURL   string `json:"play_url,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	Message   string `json:"message,omitempty"`
}

// GetPlayURL 获取播放URL
// @Summary 获取播放URL
// @Description 生成预签名的播放URL
// @Tags 录制
// @Produce json
// @Param id path string true "录制ID"
// @Param expires query int false "过期时间（小时），默认24"
// @Success 200 {object} PlayURLResponse
// @Router /api/v1/recording/{id}/play-url [get]
func (h *APIHandler) GetPlayURL(c *gin.Context) {
	recordingID := c.Param("id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "recording id is required",
		})
		return
	}

	expiresHours, _ := strconv.Atoi(c.DefaultQuery("expires", "24"))
	if expiresHours <= 0 || expiresHours > 168 {
		expiresHours = 24
	}

	expires := time.Duration(expiresHours) * time.Hour

	ctx := c.Request.Context()

	playURL, err := h.service.GeneratePlayURL(ctx, recordingID, expires)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to generate play url: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, PlayURLResponse{
		Success:   true,
		PlayURL:   playURL,
		ExpiresAt: time.Now().Add(expires).Format(time.RFC3339),
	})
}

// DeleteRecordingResponse 删除录制响应
type DeleteRecordingResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
}

// DeleteRecording 删除录制
// @Summary 删除录制
// @Description 删除录制文件和记录
// @Tags 录制
// @Produce json
// @Param id path string true "录制ID"
// @Success 200 {object} DeleteRecordingResponse
// @Router /api/v1/recording/{id} [delete]
func (h *APIHandler) DeleteRecording(c *gin.Context) {
	recordingID := c.Param("id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "recording id is required",
		})
		return
	}

	ctx := c.Request.Context()

	if err := h.service.DeleteRecording(ctx, recordingID); err != nil {
		logger.Error("删除录制失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to delete recording: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, DeleteRecordingResponse{
		Success: true,
		Message: "recording deleted",
	})
}

// ListActiveSessionsResponse 活跃会话响应
type ListActiveSessionsResponse struct {
	Success  bool               `json:"success"`
	Sessions []*RecordingSession `json:"sessions"`
}

// ListActiveSessions 列出活跃录制会话
// @Summary 列出活跃录制
// @Description 获取当前正在进行的录制列表
// @Tags 录制
// @Produce json
// @Success 200 {object} ListActiveSessionsResponse
// @Router /api/v1/recording/active [get]
func (h *APIHandler) ListActiveSessions(c *gin.Context) {
	sessions := h.service.ListActiveSessions()

	c.JSON(http.StatusOK, ListActiveSessionsResponse{
		Success:  true,
		Sessions: sessions,
	})
}

// GetRecordingSessionResponse 录制会话响应
type GetRecordingSessionResponse struct {
	Success bool               `json:"success"`
	Session *RecordingSession  `json:"session,omitempty"`
	Message string             `json:"message,omitempty"`
}

// GetRecordingSession 获取房间录制会话
// @Summary 获取房间录制状态
// @Description 获取指定房间的录制会话状态
// @Tags 录制
// @Produce json
// @Param room_id query string true "房间ID"
// @Success 200 {object} GetRecordingSessionResponse
// @Router /api/v1/recording/session [get]
func (h *APIHandler) GetRecordingSession(c *gin.Context) {
	roomID := c.Query("room_id")
	if roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "room_id is required",
		})
		return
	}

	session, exists := h.service.GetRecordingSession(roomID)
	if !exists {
		c.JSON(http.StatusOK, GetRecordingSessionResponse{
			Success: true,
			Message: "no active recording",
		})
		return
	}

	c.JSON(http.StatusOK, GetRecordingSessionResponse{
		Success: true,
		Session: session,
	})
}

// RetryUploadRequest 重试上传请求
type RetryUploadRequest struct {
	RecordingID string `json:"recording_id" binding:"required"`
}

// RetryUpload 重试上传
// @Summary 重试上传
// @Description 重新上传失败的录制文件
// @Tags 录制
// @Accept json
// @Produce json
// @Param request body RetryUploadRequest true "录制ID"
// @Success 200 {object} RecordingResponse
// @Router /api/v1/recording/retry-upload [post]
func (h *APIHandler) RetryUpload(c *gin.Context) {
	var req RetryUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request: " + err.Error(),
		})
		return
	}

	ctx := c.Request.Context()

	recording, err := h.service.GetRecording(ctx, req.RecordingID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "recording not found: " + err.Error(),
		})
		return
	}

	if recording.Status != models.RecordingStatusFailed {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "only failed recordings can be retried",
		})
		return
	}

	if _, err := h.service.repository.UpdateRecordingStatus(ctx, req.RecordingID, models.RecordingStatusProcessing, nil); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to update recording status: " + err.Error(),
		})
		return
	}

	h.service.uploadQueue <- req.RecordingID

	c.JSON(http.StatusOK, RecordingResponse{
		Success:   true,
		Recording: recording,
		Message:   "retry upload queued",
	})
}

// RegisterRoutes 注册录制路由
func (h *APIHandler) RegisterRoutes(r *gin.RouterGroup) {
	recording := r.Group("/recording")
	{
		recording.POST("/start", h.StartRecording)
		recording.POST("/stop", h.StopRecording)
		recording.GET("/active", h.ListActiveSessions)
		recording.GET("/session", h.GetRecordingSession)
		recording.GET("/list", h.ListRecordings)
		recording.POST("/retry-upload", h.RetryUpload)
		recording.GET("/:id", h.GetRecording)
		recording.DELETE("/:id", h.DeleteRecording)
		recording.GET("/:id/upload-progress", h.GetUploadProgress)
		recording.GET("/:id/play-url", h.GetPlayURL)
	}
}
