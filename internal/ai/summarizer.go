package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// SummaryResult 摘要结果
type SummaryResult struct {
	SummaryID  string            `json:"summary_id"`
	Summary    string            `json:"summary"`
	KeyPoints  []models.KeyPoint `json:"key_points"`
	Model      string            `json:"model"`
	TokensUsed int               `json:"tokens_used"`
}

// LLMSummarizer LLM摘要服务
type LLMSummarizer struct {
	config *config.AISummarizationConfig
}

// NewLLMSummarizer 创建LLM摘要服务
func NewLLMSummarizer(cfg *config.AISummarizationConfig) *LLMSummarizer {
	return &LLMSummarizer{
		config: cfg,
	}
}

// Summarize 对字幕进行摘要
func (ls *LLMSummarizer) Summarize(subtitles []SubtitleResult, progressCh chan float64) (*SummaryResult, error) {
	logger.Info("开始生成摘要", zap.Int("subtitle_count", len(subtitles)))

	if progressCh != nil {
		defer close(progressCh)
	}

	sendProgress := func(p float64, msg string) {
		if progressCh != nil {
			select {
			case progressCh <- p:
			default:
			}
		}
		logger.Debug("摘要生成进度", zap.Float64("progress", p), zap.String("message", msg))
	}

	sendProgress(10, "开始拼接字幕文本")

	fullText := ls.buildFullText(subtitles)
	if strings.TrimSpace(fullText) == "" {
		return nil, fmt.Errorf("字幕文本为空，无法生成摘要")
	}

	logger.Info("字幕文本拼接完成", zap.Int("text_length", len(fullText)))
	sendProgress(30, "字幕文本拼接完成")

	prompt := ls.buildPrompt(fullText)
	sendProgress(50, "正在调用LLM API")

	result, err := ls.callLLMAPI(prompt)
	if err != nil {
		return nil, fmt.Errorf("调用LLM API失败: %w", err)
	}

	sendProgress(90, "正在解析摘要结果")

	result.SummaryID = uuid.New().String()

	resultJSON, _ := json.Marshal(result)
	logger.Info("摘要生成完成",
		zap.String("model", result.Model),
		zap.Int("tokens_used", result.TokensUsed),
		zap.Int("keypoint_count", len(result.KeyPoints)),
		zap.String("result", string(resultJSON)),
	)

	sendProgress(100, "摘要生成完成")

	return result, nil
}

// buildFullText 拼接字幕为完整文本
func (ls *LLMSummarizer) buildFullText(subtitles []SubtitleResult) string {
	if len(subtitles) == 0 {
		return ""
	}

	sort.Slice(subtitles, func(i, j int) bool {
		return subtitles[i].StartTime < subtitles[j].StartTime
	})

	var builder strings.Builder

	for _, sub := range subtitles {
		startSec := sub.StartTime / 1000
		minutes := startSec / 60
		seconds := startSec % 60

		timeStr := fmt.Sprintf("[%02d:%02d]", minutes, seconds)
		builder.WriteString(timeStr)
		builder.WriteString(" ")
		builder.WriteString(sub.Text)
		builder.WriteString("\n")
	}

	return builder.String()
}

// buildPrompt 构建提示词
func (ls *LLMSummarizer) buildPrompt(subtitles string) string {
	prompt := ls.config.PromptTemplate
	if prompt == "" {
		prompt = defaultPromptTemplate()
	}

	prompt = strings.ReplaceAll(prompt, "{{subtitles}}", subtitles)
	prompt = strings.ReplaceAll(prompt, "{{language}}", ls.config.Language)

	return prompt
}

// defaultPromptTemplate 默认提示词模板
func defaultPromptTemplate() string {
	return `请分析以下视频字幕内容，生成专业的摘要和关键知识点。

字幕内容：
{{subtitles}}

请以严格的JSON格式返回结果，格式如下：
{
  "summary": "这里是完整的内容摘要，约200-300字，涵盖视频的核心内容",
  "key_points": [
    {
      "title": "关键知识点标题",
      "description": "该知识点的详细描述",
      "start_time": 0,
      "end_time": 60
    }
  ]
}

要求：
1. summary 部分要全面概括视频的主要内容，突出重点
2. key_points 提取3-8个最重要的知识点
3. 每个 key_point 的 start_time 和 end_time 是秒级时间戳，对应视频中的时间位置
4. 语言使用中文
5. 只返回JSON，不要有其他文字说明
6. 确保JSON格式合法，可以被直接解析`
}

// callLLMAPI 调用LLM API
func (ls *LLMSummarizer) callLLMAPI(prompt string) (*SummaryResult, error) {
	requestBody := map[string]interface{}{
		"model":       ls.config.LLMModel,
		"max_tokens":  ls.config.MaxTokens,
		"temperature": ls.config.Temperature,
		"messages": []map[string]interface{}{
			{
				"role":    "system",
				"content": "你是一个专业的内容分析助手，擅长从视频字幕中提取关键信息并生成摘要。请严格按照JSON格式返回结果。",
			},
			{
				"role":    "user",
				"content": prompt,
			},
		},
		"response_format": map[string]string{
			"type": "json_object",
		},
	}

	jsonBody, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("序列化请求失败: %w", err)
	}

	req, err := http.NewRequest("POST", ls.config.LLMAPIURL, bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("创建HTTP请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if ls.config.LLMAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+ls.config.LLMAPIKey)
	}

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用LLM API失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("LLM API返回错误: status=%d, body=%s", resp.StatusCode, string(body))
	}

	var apiResponse struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Created int    `json:"created"`
		Model   string `json:"model"`
		Usage   struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
		Choices []struct {
			Index        int    `json:"index"`
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&apiResponse); err != nil {
		return nil, fmt.Errorf("解析LLM响应失败: %w", err)
	}

	if len(apiResponse.Choices) == 0 {
		return nil, fmt.Errorf("LLM API未返回任何结果")
	}

	content := apiResponse.Choices[0].Message.Content
	logger.Debug("LLM原始响应", zap.String("content", content))

	var parsedResult struct {
		Summary   string            `json:"summary"`
		KeyPoints []models.KeyPoint `json:"key_points"`
	}

	if err := json.Unmarshal([]byte(content), &parsedResult); err != nil {
		logger.Warn("直接解析LLM响应失败，尝试提取JSON", zap.Error(err))

		jsonStart := strings.Index(content, "{")
		jsonEnd := strings.LastIndex(content, "}")
		if jsonStart >= 0 && jsonEnd > jsonStart {
			jsonContent := content[jsonStart : jsonEnd+1]
			if err := json.Unmarshal([]byte(jsonContent), &parsedResult); err != nil {
				return nil, fmt.Errorf("解析LLM JSON响应失败: %w, content: %s", err, content)
			}
		} else {
			return nil, fmt.Errorf("无法从LLM响应中提取JSON: %s", content)
		}
	}

	for i := range parsedResult.KeyPoints {
		if parsedResult.KeyPoints[i].EndTime == 0 && parsedResult.KeyPoints[i].StartTime > 0 {
			parsedResult.KeyPoints[i].EndTime = parsedResult.KeyPoints[i].StartTime + 60
		}
	}

	result := &SummaryResult{
		Summary:    parsedResult.Summary,
		KeyPoints:  parsedResult.KeyPoints,
		Model:      apiResponse.Model,
		TokensUsed: apiResponse.Usage.TotalTokens,
	}

	return result, nil
}
