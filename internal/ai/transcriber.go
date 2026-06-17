package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
)

// SubtitleResult 字幕识别结果
type SubtitleResult struct {
	SubtitleID string  `json:"subtitle_id"`
	StartTime  int     `json:"start_time"` // ms
	EndTime    int     `json:"end_time"`   // ms
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// WhisperTranscriber Whisper语音识别器
type WhisperTranscriber struct {
	config     *config.AITranscriptionConfig
	tmpDir     string
	ffmpegPath string
}

// NewWhisperTranscriber 创建Whisper语音识别器
func NewWhisperTranscriber(cfg *config.AITranscriptionConfig, tmpDir string, ffmpegPath string) *WhisperTranscriber {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	return &WhisperTranscriber{
		config:     cfg,
		tmpDir:     tmpDir,
		ffmpegPath: ffmpegPath,
	}
}

// Transcribe 对视频进行语音识别生成字幕
func (wt *WhisperTranscriber) Transcribe(videoPath string, progressCh chan float64) ([]SubtitleResult, error) {
	logger.Info("开始语音识别", zap.String("video_path", videoPath))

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
		logger.Debug("语音识别进度", zap.Float64("progress", p), zap.String("message", msg))
	}

	sendProgress(5, "开始提取音频")

	audioPath := filepath.Join(wt.tmpDir, "audio_"+uuid.New().String()[:8]+".wav")
	if err := wt.extractAudio(videoPath, audioPath); err != nil {
		return nil, fmt.Errorf("提取音频失败: %w", err)
	}
	defer os.Remove(audioPath)

	logger.Info("音频提取完成", zap.String("audio_path", audioPath))
	sendProgress(20, "音频提取完成，开始分割音频块")

	chunksDir := filepath.Join(wt.tmpDir, "chunks_"+uuid.New().String()[:8])
	if err := os.MkdirAll(chunksDir, 0755); err != nil {
		return nil, fmt.Errorf("创建音频块目录失败: %w", err)
	}
	defer os.RemoveAll(chunksDir)

	chunkFiles, err := wt.splitAudio(audioPath, chunksDir, wt.config.ChunkDuration)
	if err != nil {
		return nil, fmt.Errorf("分割音频失败: %w", err)
	}

	sort.Strings(chunkFiles)
	totalChunks := len(chunkFiles)
	logger.Info("音频分割完成", zap.Int("chunk_count", totalChunks))
	sendProgress(30, fmt.Sprintf("音频分割完成，共 %d 块", totalChunks))

	var allSubtitles []SubtitleResult

	for idx, chunkFile := range chunkFiles {
		progress := 30 + float64(idx+1)/float64(totalChunks)*60
		if int(progress)%10 == 0 {
			sendProgress(progress, fmt.Sprintf("正在识别第 %d/%d 块音频", idx+1, totalChunks))
		}

		subtitles, err := wt.transcribeChunk(chunkFile, idx*wt.config.ChunkDuration*1000)
		if err != nil {
			logger.Warn("音频块识别失败",
				zap.String("chunk", chunkFile),
				zap.Int("chunk_index", idx),
				zap.Error(err),
			)
			continue
		}

		allSubtitles = append(allSubtitles, subtitles...)
	}

	sendProgress(95, "正在合并字幕结果")

	mergedSubtitles := wt.mergeSubtitles(allSubtitles)

	for i := range mergedSubtitles {
		mergedSubtitles[i].SubtitleID = uuid.New().String()
	}

	subtitlesJSON, _ := json.Marshal(mergedSubtitles)
	logger.Info("语音识别完成",
		zap.Int("subtitle_count", len(mergedSubtitles)),
		zap.String("subtitles", string(subtitlesJSON)),
	)

	sendProgress(100, "语音识别完成")

	return mergedSubtitles, nil
}

// extractAudio 从视频中提取16kHz单声道wav音频
func (wt *WhisperTranscriber) extractAudio(videoPath, audioPath string) error {
	cmd := exec.Command(wt.getFFmpegPath(),
		"-i", videoPath,
		"-vn",
		"-acodec", "pcm_s16le",
		"-ar", strconv.Itoa(wt.config.AudioSampleRate),
		"-ac", "1",
		"-y",
		audioPath,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	logger.Info("开始提取音频",
		zap.String("video", videoPath),
		zap.String("audio", audioPath),
		zap.Int("sample_rate", wt.config.AudioSampleRate),
	)

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg提取音频失败: %w, stderr: %s", err, stderr.String())
	}

	return nil
}

// splitAudio 按指定时长切割音频
func (wt *WhisperTranscriber) splitAudio(audioPath, outputDir string, chunkDur int) ([]string, error) {
	outputPattern := filepath.Join(outputDir, "chunk_%03d.wav")

	cmd := exec.Command(wt.getFFmpegPath(),
		"-i", audioPath,
		"-f", "segment",
		"-segment_time", strconv.Itoa(chunkDur),
		"-c", "copy",
		"-y",
		outputPattern,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	logger.Info("开始分割音频",
		zap.String("audio", audioPath),
		zap.Int("chunk_duration", chunkDur),
		zap.String("output_dir", outputDir),
	)

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg分割音频失败: %w, stderr: %s", err, stderr.String())
	}

	chunkFiles, err := filepath.Glob(filepath.Join(outputDir, "chunk_*.wav"))
	if err != nil {
		return nil, fmt.Errorf("获取音频块列表失败: %w", err)
	}

	return chunkFiles, nil
}

// transcribeChunk 识别单个音频块
func (wt *WhisperTranscriber) transcribeChunk(chunkFile string, timeOffsetMs int) ([]SubtitleResult, error) {
	file, err := os.Open(chunkFile)
	if err != nil {
		return nil, fmt.Errorf("打开音频文件失败: %w", err)
	}
	defer file.Close()

	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)

	_ = writer.WriteField("model", wt.config.WhisperModel)
	_ = writer.WriteField("language", wt.config.Language)
	_ = writer.WriteField("response_format", "verbose_json")
	_ = writer.WriteField("temperature", "0")

	part, err := writer.CreateFormFile("file", filepath.Base(chunkFile))
	if err != nil {
		return nil, fmt.Errorf("创建表单文件失败: %w", err)
	}

	if _, err := io.Copy(part, file); err != nil {
		return nil, fmt.Errorf("复制文件内容失败: %w", err)
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("关闭表单写入器失败: %w", err)
	}

	req, err := http.NewRequest("POST", wt.config.WhisperAPIURL, &requestBody)
	if err != nil {
		return nil, fmt.Errorf("创建HTTP请求失败: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	if wt.config.WhisperAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+wt.config.WhisperAPIKey)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用Whisper API失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Whisper API返回错误: status=%d, body=%s", resp.StatusCode, string(body))
	}

	var result struct {
		Segments []struct {
			ID        int     `json:"id"`
			Start     float64 `json:"start"`
			End       float64 `json:"end"`
			Text      string  `json:"text"`
			NoSpeech  bool    `json:"no_speech_prob"`
			AvgLogProb float64 `json:"avg_logprob"`
		} `json:"segments"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析Whisper响应失败: %w", err)
	}

	var subtitles []SubtitleResult
	for _, seg := range result.Segments {
		text := bytes.TrimSpace([]byte(seg.Text))
		if len(text) == 0 {
			continue
		}

		confidence := 1.0
		if seg.AvgLogProb < 0 {
			confidence = 1.0 + seg.AvgLogProb/10.0
			if confidence < 0 {
				confidence = 0
			}
			if confidence > 1 {
				confidence = 1
			}
		}

		subtitle := SubtitleResult{
			StartTime:  int(seg.Start*1000) + timeOffsetMs,
			EndTime:    int(seg.End*1000) + timeOffsetMs,
			Text:       string(text),
			Confidence: confidence,
		}
		subtitles = append(subtitles, subtitle)
	}

	return subtitles, nil
}

// mergeSubtitles 合并字幕，处理重叠和时间调整
func (wt *WhisperTranscriber) mergeSubtitles(subtitles []SubtitleResult) []SubtitleResult {
	if len(subtitles) == 0 {
		return subtitles
	}

	sort.Slice(subtitles, func(i, j int) bool {
		return subtitles[i].StartTime < subtitles[j].StartTime
	})

	var merged []SubtitleResult
	var current *SubtitleResult

	for i := range subtitles {
		sub := &subtitles[i]

		if current == nil {
			current = sub
			continue
		}

		gap := sub.StartTime - current.EndTime

		if gap < 500 && sub.Confidence > 0.5 {
			current.EndTime = sub.EndTime
			current.Text += " " + sub.Text
			current.Confidence = (current.Confidence + sub.Confidence) / 2
		} else {
			merged = append(merged, *current)
			current = sub
		}
	}

	if current != nil {
		merged = append(merged, *current)
	}

	return merged
}

// getFFmpegPath 获取ffmpeg路径
func (wt *WhisperTranscriber) getFFmpegPath() string {
	return wt.ffmpegPath
}
