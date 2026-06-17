package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"live-platform/internal/config"
	"live-platform/internal/logger"
)

// ChapterResult 章节检测结果
type ChapterResult struct {
	ChapterID     string  `json:"chapter_id"`
	StartTime     int     `json:"start_time"`
	EndTime       int     `json:"end_time"`
	Title         string  `json:"title"`
	FrameScore    float64 `json:"frame_score"`
	SlideImageURL string  `json:"slide_image_url"`
	ThumbnailURL  string  `json:"thumbnail_url"`
}

// ChapterDetector PPT切换帧检测器
type ChapterDetector struct {
	config *config.AIChapterDetectionConfig
	tmpDir string
}

// NewChapterDetector 创建PPT切换帧检测器
func NewChapterDetector(cfg *config.AIChapterDetectionConfig, tmpDir string) *ChapterDetector {
	return &ChapterDetector{
		config: cfg,
		tmpDir: tmpDir,
	}
}

// DetectChapters 检测视频中的PPT切换章节
func (cd *ChapterDetector) DetectChapters(videoPath string, progressCh chan float64, recordingID string) ([]ChapterResult, error) {
	logger.Info("开始检测PPT章节",
		zap.String("video_path", videoPath),
		zap.String("recording_id", recordingID),
	)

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
		logger.Debug("章节检测进度", zap.Float64("progress", p), zap.String("message", msg))
	}

	sendProgress(5, "开始获取视频信息")

	duration, err := cd.getVideoDuration(videoPath)
	if err != nil {
		return nil, fmt.Errorf("获取视频时长失败: %w", err)
	}

	logger.Info("视频时长获取成功", zap.Float64("duration", duration))
	sendProgress(10, fmt.Sprintf("视频时长: %.1f秒", duration))

	framesDir := filepath.Join(cd.tmpDir, "frames_"+uuid.New().String()[:8])
	if err := os.MkdirAll(framesDir, 0755); err != nil {
		return nil, fmt.Errorf("创建帧目录失败: %w", err)
	}
	defer os.RemoveAll(framesDir)

	sendProgress(15, "开始抽取视频帧")
	if err := cd.extractFrames(videoPath, framesDir, cd.config.FrameInterval); err != nil {
		return nil, fmt.Errorf("抽取视频帧失败: %w", err)
	}

	frameFiles, err := filepath.Glob(filepath.Join(framesDir, "frame_*.jpg"))
	if err != nil {
		return nil, fmt.Errorf("获取帧文件列表失败: %w", err)
	}

	if len(frameFiles) < 2 {
		logger.Warn("帧数量不足，无法检测切换点", zap.Int("frame_count", len(frameFiles)))
		return []ChapterResult{}, nil
	}

	sort.Strings(frameFiles)
	totalFrames := len(frameFiles)
	logger.Info("帧抽取完成", zap.Int("frame_count", totalFrames))

	type switchPoint struct {
		timeSec  int
		score    float64
		frameIdx int
	}

	var switchPoints []switchPoint
	lastSwitchTime := -cd.config.MinChapterInterval

	for i := 0; i < totalFrames-1; i++ {
		progress := 20 + float64(i)/float64(totalFrames-1)*50
		if int(progress)%10 == 0 {
			sendProgress(progress, fmt.Sprintf("正在分析帧 %d/%d", i+1, totalFrames))
		}

		diff, err := cd.calculateHistogramDiff(frameFiles[i], frameFiles[i+1])
		if err != nil {
			logger.Warn("计算帧差异失败",
				zap.String("frame1", frameFiles[i]),
				zap.String("frame2", frameFiles[i+1]),
				zap.Error(err),
			)
			continue
		}

		timeSec := int(float64(i+1) * cd.config.FrameInterval)

		if diff > cd.config.SimilarityThreshold && timeSec-lastSwitchTime >= cd.config.MinChapterInterval {
			switchPoints = append(switchPoints, switchPoint{
				timeSec:  timeSec,
				score:    diff,
				frameIdx: i + 1,
			})
			lastSwitchTime = timeSec
			logger.Debug("检测到切换点",
				zap.Int("time_sec", timeSec),
				zap.Float64("score", diff),
				zap.Int("frame_idx", i+1),
			)
		}
	}

	sendProgress(70, fmt.Sprintf("检测到 %d 个切换点", len(switchPoints)))

	var chapters []ChapterResult
	totalPoints := len(switchPoints)

	for idx, sp := range switchPoints {
		progress := 70 + float64(idx+1)/float64(totalPoints)*20
		sendProgress(progress, fmt.Sprintf("处理切换点 %d/%d", idx+1, totalPoints))

		slideURL, thumbURL, err := cd.saveSlideImage(
			frameFiles[sp.frameIdx],
			cd.config.SlideImageDir,
			cd.config.ThumbnailDir,
			recordingID,
			sp.timeSec,
		)
		if err != nil {
			logger.Warn("保存幻灯片图片失败",
				zap.Int("time_sec", sp.timeSec),
				zap.Error(err),
			)
		}

		endTime := 0
		if idx < len(switchPoints)-1 {
			endTime = switchPoints[idx+1].timeSec
		} else {
			endTime = int(duration)
		}

		chapter := ChapterResult{
			ChapterID:     uuid.New().String(),
			StartTime:     sp.timeSec,
			EndTime:       endTime,
			Title:         fmt.Sprintf("第%d章", idx+1),
			FrameScore:    sp.score,
			SlideImageURL: slideURL,
			ThumbnailURL:  thumbURL,
		}
		chapters = append(chapters, chapter)
	}

	sendProgress(95, "正在保存结果")

	if len(chapters) > 0 {
		chapters[0].StartTime = 0
	}

	chaptersJSON, _ := json.Marshal(chapters)
	logger.Info("章节检测完成",
		zap.Int("chapter_count", len(chapters)),
		zap.String("chapters", string(chaptersJSON)),
	)

	sendProgress(100, "章节检测完成")

	return chapters, nil
}

// getVideoDuration 使用ffprobe获取视频时长
func (cd *ChapterDetector) getVideoDuration(videoPath string) (float64, error) {
	cmd := exec.Command(cd.config.FFprobePath,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		videoPath,
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("ffprobe执行失败: %w, stderr: %s", err, stderr.String())
	}

	var duration float64
	if _, err := fmt.Sscanf(strings.TrimSpace(stdout.String()), "%f", &duration); err != nil {
		return 0, fmt.Errorf("解析视频时长失败: %w", err)
	}

	return duration, nil
}

// extractFrames 使用ffmpeg按指定间隔抽取帧
func (cd *ChapterDetector) extractFrames(videoPath, outputDir string, interval float64) error {
	outputPattern := filepath.Join(outputDir, "frame_%06d.jpg")

	cmd := exec.Command(cd.config.FFmpegPath,
		"-i", videoPath,
		"-vf", fmt.Sprintf("fps=1/%f", interval),
		"-q:v", "2",
		"-y",
		outputPattern,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	logger.Info("开始抽取视频帧",
		zap.String("video", videoPath),
		zap.Float64("interval", interval),
		zap.String("output_dir", outputDir),
	)

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg抽帧失败: %w, stderr: %s", err, stderr.String())
	}

	return nil
}

// calculateHistogramDiff 计算两张图片的灰度直方图差异
// 返回值范围 0-1，1表示完全不同
func (cd *ChapterDetector) calculateHistogramDiff(imgPath1, imgPath2 string) (float64, error) {
	hist1, err := cd.calcGrayHistogram(imgPath1)
	if err != nil {
		return 0, fmt.Errorf("计算图1直方图失败: %w", err)
	}

	hist2, err := cd.calcGrayHistogram(imgPath2)
	if err != nil {
		return 0, fmt.Errorf("计算图2直方图失败: %w", err)
	}

	similarity := cd.cosineSimilarity(hist1, hist2)
	diff := 1.0 - similarity

	if diff < 0 {
		diff = 0
	}
	if diff > 1 {
		diff = 1
	}

	return diff, nil
}

// calcGrayHistogram 计算灰度直方图（256 bin）
func (cd *ChapterDetector) calcGrayHistogram(imgPath string) ([]float64, error) {
	file, err := os.Open(imgPath)
	if err != nil {
		return nil, fmt.Errorf("打开图片失败: %w", err)
	}
	defer file.Close()

	img, err := jpeg.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("解码图片失败: %w", err)
	}

	bounds := img.Bounds()
	histogram := make([]float64, 256)
	totalPixels := 0

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()

			gray := uint8((0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)))
			histogram[gray]++
			totalPixels++
		}
	}

	for i := range histogram {
		histogram[i] /= float64(totalPixels)
	}

	return histogram, nil
}

// cosineSimilarity 计算余弦相似度
func (cd *ChapterDetector) cosineSimilarity(v1, v2 []float64) float64 {
	var dotProduct, norm1, norm2 float64

	for i := range v1 {
		dotProduct += v1[i] * v2[i]
		norm1 += v1[i] * v1[i]
		norm2 += v2[i] * v2[i]
	}

	if norm1 == 0 || norm2 == 0 {
		return 0
	}

	return dotProduct / (math.Sqrt(norm1) * math.Sqrt(norm2))
}

// saveSlideImage 保存幻灯片截图和缩略图
func (cd *ChapterDetector) saveSlideImage(framePath, slideDir, thumbnailDir string, recordingID string, timeSec int) (slideURL, thumbURL string, err error) {
	if !cd.config.ExtractSlideImages {
		return "", "", nil
	}

	frameFile, err := os.Open(framePath)
	if err != nil {
		return "", "", fmt.Errorf("打开帧文件失败: %w", err)
	}
	defer frameFile.Close()

	img, err := jpeg.Decode(frameFile)
	if err != nil {
		return "", "", fmt.Errorf("解码帧图片失败: %w", err)
	}

	if err := os.MkdirAll(slideDir, 0755); err != nil {
		return "", "", fmt.Errorf("创建幻灯片目录失败: %w", err)
	}
	if err := os.MkdirAll(thumbnailDir, 0755); err != nil {
		return "", "", fmt.Errorf("创建缩略图目录失败: %w", err)
	}

	slideFileName := fmt.Sprintf("%s_slide_%d.jpg", recordingID, timeSec)
	slideFilePath := filepath.Join(slideDir, slideFileName)

	slideFile, err := os.Create(slideFilePath)
	if err != nil {
		return "", "", fmt.Errorf("创建幻灯片文件失败: %w", err)
	}
	defer slideFile.Close()

	if err := jpeg.Encode(slideFile, img, &jpeg.Options{Quality: 90}); err != nil {
		return "", "", fmt.Errorf("保存幻灯片失败: %w", err)
	}

	thumbFileName := fmt.Sprintf("%s_thumb_%d.jpg", recordingID, timeSec)
	thumbFilePath := filepath.Join(thumbnailDir, thumbFileName)

	thumbImg := cd.createThumbnail(img, 320, 180)
	thumbFile, err := os.Create(thumbFilePath)
	if err != nil {
		return "", "", fmt.Errorf("创建缩略图文件失败: %w", err)
	}
	defer thumbFile.Close()

	if err := jpeg.Encode(thumbFile, thumbImg, &jpeg.Options{Quality: 70}); err != nil {
		return "", "", fmt.Errorf("保存缩略图失败: %w", err)
	}

	slideURL = slideFilePath
	thumbURL = thumbFilePath

	logger.Debug("幻灯片图片已保存",
		zap.String("slide_path", slideFilePath),
		zap.String("thumb_path", thumbFilePath),
		zap.Int("time_sec", timeSec),
	)

	return slideURL, thumbURL, nil
}

// createThumbnail 创建缩略图（简单的等比例缩放）
func (cd *ChapterDetector) createThumbnail(img image.Image, maxWidth, maxHeight int) image.Image {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	scale := math.Min(float64(maxWidth)/float64(width), float64(maxHeight)/float64(height))
	newWidth := int(float64(width) * scale)
	newHeight := int(float64(height) * scale)

	thumb := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))

	for y := 0; y < newHeight; y++ {
		for x := 0; x < newWidth; x++ {
			srcX := int(float64(x) / scale)
			srcY := int(float64(y) / scale)
			thumb.Set(x, y, img.At(bounds.Min.X+srcX, bounds.Min.Y+srcY))
		}
	}

	return thumb
}
