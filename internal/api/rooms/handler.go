package rooms

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/middleware"
)

type RoomHandler struct {
	service *RoomService
	repo    *RoomRepository
}

func NewRoomHandler(service *RoomService, repo *RoomRepository) *RoomHandler {
	return &RoomHandler{
		service: service,
		repo:    repo,
	}
}

func (h *RoomHandler) RegisterRoutes(r *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	rooms := r.Group("/rooms")
	{
		rooms.POST("", authMiddleware, h.CreateRoom)
		rooms.GET("", authMiddleware, h.ListRooms)
		rooms.GET("/:roomId", authMiddleware, h.GetRoom)

		room := rooms.Group("/:roomId")
		room.Use(middleware.RoomPermissionMiddleware(h.repo))
		{
			room.PUT("", h.UpdateRoom)
			room.DELETE("", h.DeleteRoom)
			room.POST("/start", h.StartLive)
			room.POST("/end", h.EndLive)
			room.GET("/stream-key", h.GetStreamKey)
		}
	}
}

func (h *RoomHandler) CreateRoom(c *gin.Context) {
	var req CreateRoomRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误: " + err.Error()})
		return
	}

	userID := middleware.GetUserID(c)
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "用户未认证"})
		return
	}
	req.OwnerID = userID

	room, err := h.service.CreateRoom(c.Request.Context(), &req)
	if err != nil {
		logger.Error("创建房间失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "房间创建成功",
		"room":    room,
	})
}

func (h *RoomHandler) ListRooms(c *gin.Context) {
	query := RoomListQuery{
		OwnerID:  c.Query("owner_id"),
		Status:   c.Query("status"),
		Page:     parseInt(c.Query("page"), 1),
		PageSize: parseInt(c.Query("page_size"), 20),
	}

	rooms, total, err := h.service.ListRooms(c.Request.Context(), query)
	if err != nil {
		logger.Error("获取房间列表失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"rooms": rooms,
		"pagination": gin.H{
			"page":       query.Page,
			"page_size":  query.PageSize,
			"total":      total,
			"total_page": (total + int64(query.PageSize) - 1) / int64(query.PageSize),
		},
	})
}

func (h *RoomHandler) GetRoom(c *gin.Context) {
	roomID := c.Param("roomId")

	room, err := h.service.GetRoom(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("获取房间详情失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusNotFound, gin.H{"error": "房间不存在"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"room": room,
	})
}

func (h *RoomHandler) UpdateRoom(c *gin.Context) {
	roomID := c.Param("roomId")

	var req UpdateRoomRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误: " + err.Error()})
		return
	}

	room, err := h.service.UpdateRoom(c.Request.Context(), roomID, &req)
	if err != nil {
		logger.Error("更新房间失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "房间更新成功",
		"room":    room,
	})
}

func (h *RoomHandler) DeleteRoom(c *gin.Context) {
	roomID := c.Param("roomId")

	err := h.service.DeleteRoom(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("删除房间失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "房间删除成功",
	})
}

func (h *RoomHandler) StartLive(c *gin.Context) {
	roomID := c.Param("roomId")

	session, err := h.service.StartLive(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("开始直播失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":    "直播已开始",
		"stream_key": session.StreamKey,
		"session_id": session.SessionID,
	})
}

func (h *RoomHandler) EndLive(c *gin.Context) {
	roomID := c.Param("roomId")

	err := h.service.EndLive(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("结束直播失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "直播已结束",
	})
}

func (h *RoomHandler) GetStreamKey(c *gin.Context) {
	roomID := c.Param("roomId")

	streamKey, err := h.service.GetStreamKey(c.Request.Context(), roomID)
	if err != nil {
		logger.Error("获取推流密钥失败", zap.String("room_id", roomID), zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"stream_key": streamKey,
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
