package middleware

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/models"
)

func RoomPermissionMiddleware(roomRepo RoomRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		roomID := c.Param("roomId")
		if roomID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "房间ID不能为空"})
			c.Abort()
			return
		}

		userID := GetUserID(c)
		if userID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "用户未认证"})
			c.Abort()
			return
		}

		room, err := roomRepo.GetByRoomID(c.Request.Context(), roomID)
		if err != nil {
			logger.Error("获取房间信息失败",
				zap.String("room_id", roomID),
				zap.Error(err),
			)
			c.JSON(http.StatusNotFound, gin.H{"error": "房间不存在"})
			c.Abort()
			return
		}

		if room.OwnerID != userID {
			logger.Warn("无房间操作权限",
				zap.String("user_id", userID),
				zap.String("room_id", roomID),
				zap.String("owner_id", room.OwnerID),
			)
			c.JSON(http.StatusForbidden, gin.H{"error": "无房间操作权限"})
			c.Abort()
			return
		}

		c.Set("room", room)
		c.Next()
	}
}

func GetRoom(c *gin.Context) *models.Room {
	if room, exists := c.Get("room"); exists {
		if r, ok := room.(*models.Room); ok {
			return r
		}
	}
	return nil
}
