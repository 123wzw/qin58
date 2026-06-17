package ai

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

// APIHandler API处理器
type APIHandler struct {
	service *AIService
}

// NewAPIHandler 创建API处理器
func NewAPIHandler(service *AIService) *APIHandler {
	return &APIHandler{
		service: service,
	}
}

// RegisterRoutes 注册路由
func (h *APIHandler) RegisterRoutes(r *gin.RouterGroup) {
	ai := r.Group("/ai")
	{
		ai.GET("/tasks/:recording_id", h.GetTasks)
		ai.GET("/progress/:task_id", h.service.GetSSEHandler().HandleProgress)
		ai.POST("/process/:recording_id", h.ProcessRecording)

		ai.GET("/:recording_id/chapters", h.GetChapters)
		ai.PUT("/chapters/:chapter_id", h.UpdateChapter)
		ai.DELETE("/chapters/:chapter_id", h.DeleteChapter)

		ai.GET("/:recording_id/subtitles", h.GetSubtitles)
		ai.GET("/:recording_id/subtitles/search", h.SearchSubtitles)

		ai.GET("/:recording_id/summary", h.GetSummary)
		ai.GET("/:recording_id/export.md", h.ExportMarkdown)
	}
}

// ========== 任务相关 ==========

// GetTasks 获取录制的所有AI任务
// @Summary 获取AI任务列表
// @Description 获取指定录制的所有AI处理任务
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Success 200 {array} models.AITask
// @Router /api/v1/ai/tasks/{recording_id} [get]
func (h *APIHandler) GetTasks(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	tasks, err := h.service.GetTasksByRecording(c.Request.Context(), recordingID)
	if err != nil {
		logger.Error("获取任务列表失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取任务列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    tasks,
	})
}

// ProcessRecording 启动AI处理
// @Summary 启动AI处理
// @Description 启动指定录制的所有AI处理任务（章节检测、转录、摘要）
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Success 200 {array} models.AITask
// @Router /api/v1/ai/process/{recording_id} [post]
func (h *APIHandler) ProcessRecording(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	tasks, err := h.service.SubmitAllTasks(recordingID)
	if err != nil {
		logger.Error("提交AI任务失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "任务已提交",
		"data":    tasks,
	})
}

// ========== 章节相关 ==========

// GetChapters 获取章节列表
// @Summary 获取章节列表
// @Description 获取指定录制的所有章节
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Success 200 {array} models.Chapter
// @Router /api/v1/ai/{recording_id}/chapters [get]
func (h *APIHandler) GetChapters(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	chapters, err := h.service.GetChapters(c.Request.Context(), recordingID)
	if err != nil {
		logger.Error("获取章节列表失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取章节列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    chapters,
	})
}

// UpdateChapterRequest 更新章节请求
type UpdateChapterRequest struct {
	Title       string `json:"title" binding:"required"`
	Description string `json:"description"`
}

// UpdateChapter 更新章节
// @Summary 更新章节
// @Description 更新章节标题和描述
// @Tags AI
// @Accept json
// @Produce json
// @Param chapter_id path string true "章节ID"
// @Param request body UpdateChapterRequest true "章节信息"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/ai/chapters/{chapter_id} [put]
func (h *APIHandler) UpdateChapter(c *gin.Context) {
	chapterID := c.Param("chapter_id")
	if chapterID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "chapter_id is required"})
		return
	}

	var req UpdateChapterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求参数"})
		return
	}

	if err := h.service.UpdateChapter(c.Request.Context(), chapterID, req.Title, req.Description); err != nil {
		logger.Error("更新章节失败",
			zap.Error(err),
			zap.String("chapter_id", chapterID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "更新成功",
	})
}

// DeleteChapter 删除章节
// @Summary 删除章节
// @Description 删除指定章节
// @Tags AI
// @Accept json
// @Produce json
// @Param chapter_id path string true "章节ID"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/ai/chapters/{chapter_id} [delete]
func (h *APIHandler) DeleteChapter(c *gin.Context) {
	chapterID := c.Param("chapter_id")
	if chapterID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "chapter_id is required"})
		return
	}

	if err := h.service.DeleteChapter(c.Request.Context(), chapterID); err != nil {
		logger.Error("删除章节失败",
			zap.Error(err),
			zap.String("chapter_id", chapterID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "删除成功",
	})
}

// ========== 字幕相关 ==========

// GetSubtitles 获取字幕列表
// @Summary 获取字幕列表
// @Description 获取指定录制的所有字幕
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Param language query string false "语言代码" default(zh)
// @Success 200 {array} models.Subtitle
// @Router /api/v1/ai/{recording_id}/subtitles [get]
func (h *APIHandler) GetSubtitles(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	language := c.DefaultQuery("language", "zh")

	subtitles, err := h.service.GetSubtitles(c.Request.Context(), recordingID, language)
	if err != nil {
		logger.Error("获取字幕列表失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取字幕列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    subtitles,
	})
}

// SearchSubtitles 搜索字幕
// @Summary 搜索字幕
// @Description 使用PostgreSQL全文搜索字幕内容
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Param q query string true "搜索关键词"
// @Success 200 {array} models.Subtitle
// @Router /api/v1/ai/{recording_id}/subtitles/search [get]
func (h *APIHandler) SearchSubtitles(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	query := c.Query("q")
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "search query 'q' is required"})
		return
	}

	subtitles, err := h.service.SearchSubtitles(c.Request.Context(), recordingID, query)
	if err != nil {
		logger.Error("搜索字幕失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
			zap.String("query", query),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "搜索字幕失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    subtitles,
	})
}

// ========== 摘要相关 ==========

// GetSummary 获取摘要
// @Summary 获取内容摘要
// @Description 获取指定录制的内容摘要和关键知识点
// @Tags AI
// @Accept json
// @Produce json
// @Param recording_id path string true "录制ID"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/ai/{recording_id}/summary [get]
func (h *APIHandler) GetSummary(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	summary, keyPoints, err := h.service.GetSummary(c.Request.Context(), recordingID)
	if err != nil {
		logger.Error("获取摘要失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"summary":    summary,
			"key_points": keyPoints,
		},
	})
}

// ========== 导出相关 ==========

// ExportMarkdown 导出Markdown
// @Summary 导出Markdown
// @Description 导出包含摘要、章节、字幕的完整Markdown文档
// @Tags AI
// @Accept json
// @Produce text/markdown
// @Param recording_id path string true "录制ID"
// @Success 200 {string} string "Markdown文档"
// @Router /api/v1/ai/{recording_id}/export.md [get]
func (h *APIHandler) ExportMarkdown(c *gin.Context) {
	recordingID := c.Param("recording_id")
	if recordingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recording_id is required"})
		return
	}

	markdown, err := h.service.ExportMarkdown(c.Request.Context(), recordingID)
	if err != nil {
		logger.Error("导出Markdown失败",
			zap.Error(err),
			zap.String("recording_id", recordingID),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	filename := "export.md"
	if rec, err := h.service.GetRepository().GetRecordingByID(c.Request.Context(), recordingID); err == nil {
		if rec.Title != "" {
			filename = rec.Title + ".md"
		}
	}

	c.Header("Content-Type", "text/markdown; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.Header("Content-Length", strconv.Itoa(len(markdown)))
	c.String(http.StatusOK, markdown)
}

// ========== 辅助方法 ==========

// GetService 获取服务实例
func (h *APIHandler) GetService() *AIService {
	return h.service
}
