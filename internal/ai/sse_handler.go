package ai

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
)

// SSEHandler SSE处理器
type SSEHandler struct {
	progressMgr *ProgressManager
	cfg         *config.AIConfig
}

// NewSSEHandler 创建SSE处理器
func NewSSEHandler(pm *ProgressManager, cfg *config.AIConfig) *SSEHandler {
	return &SSEHandler{
		progressMgr: pm,
		cfg:         cfg,
	}
}

// HandleProgress 处理SSE进度推送
// @Summary SSE进度推送
// @Description 服务器推送事件，实时推送任务处理进度
// @Tags AI
// @Accept json
// @Produce text/event-stream
// @Param task_id path string true "任务ID"
// @Success 200 {string} string "SSE事件流"
// @Router /api/v1/ai/progress/{task_id} [get]
func (h *SSEHandler) HandleProgress(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		c.JSON(400, gin.H{"error": "task_id is required"})
		return
	}

	logger.Info("SSE连接建立", zap.String("task_id", taskID))

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Access-Control-Allow-Origin", "*")

	subscribeCh, unsubscribe := h.progressMgr.Subscribe(taskID)
	defer func() {
		unsubscribe()
		logger.Info("SSE连接已关闭", zap.String("task_id", taskID))
	}()

	keepaliveInterval := time.Duration(h.cfg.SSEKeepaliveInterval) * time.Second
	if keepaliveInterval <= 0 {
		keepaliveInterval = 30 * time.Second
	}

	ticker := time.NewTicker(keepaliveInterval)
	defer ticker.Stop()

	eventID := 1

	flusher, ok := c.Writer.(gin.ResponseWriter)
	if !ok {
		logger.Error("不支持SSE响应写入")
		return
	}

	c.Writer.WriteString(fmt.Sprintf("id: %d\n", eventID))
	c.Writer.WriteString("event: connected\n")
	c.Writer.WriteString("data: {\"message\":\"SSE连接已建立\"}\n\n")
	c.Writer.Flush()
	eventID++

	for {
		select {
		case <-c.Request.Context().Done():
			logger.Debug("客户端断开连接", zap.String("task_id", taskID))
			return
		case event, ok := <-subscribeCh:
			if !ok {
				c.Writer.WriteString(fmt.Sprintf("id: %d\n", eventID))
				c.Writer.WriteString("event: complete\n")
				c.Writer.WriteString("data: {\"message\":\"任务处理完成\"}\n\n")
				flusher.Flush()
				return
			}

			eventData, err := json.Marshal(event)
			if err != nil {
				logger.Error("序列化进度事件失败",
					zap.Error(err),
					zap.String("task_id", taskID),
				)
				continue
			}

			c.Writer.WriteString(fmt.Sprintf("id: %d\n", eventID))
			c.Writer.WriteString("event: progress\n")
			c.Writer.WriteString(fmt.Sprintf("data: %s\n\n", string(eventData)))
			flusher.Flush()
			eventID++

			logger.Debug("SSE进度事件已发送",
				zap.String("task_id", taskID),
				zap.Int("progress", event.Progress),
				zap.String("status", event.Status),
			)
		case <-ticker.C:
			c.Writer.WriteString(fmt.Sprintf("id: %d\n", eventID))
			c.Writer.WriteString(":keep-alive\n\n")
			flusher.Flush()
			eventID++

			logger.Debug("SSE心跳已发送", zap.String("task_id", taskID))
		}
	}
}
