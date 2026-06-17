package abr

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// QualityLevel 质量等级
type QualityLevel struct {
	Name          string `json:"name"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	VideoBitrate  int64  `json:"video_bitrate"`
	AudioBitrate  int64  `json:"audio_bitrate"`
	FPS           int    `json:"fps"`
	BandwidthBps  int64  `json:"bandwidth_bps"`
	Priority      int    `json:"priority"`
}

// Quality1080p 1080p 全高清
var Quality1080p = QualityLevel{
	Name:         "1080p",
	Width:        1920,
	Height:       1080,
	VideoBitrate: 5_000_000,
	AudioBitrate: 128_000,
	FPS:          30,
	BandwidthBps: 5_128_000,
	Priority:     3,
}

// Quality720p 720p 高清
var Quality720p = QualityLevel{
	Name:         "720p",
	Width:        1280,
	Height:       720,
	VideoBitrate: 2_500_000,
	AudioBitrate: 128_000,
	FPS:          30,
	BandwidthBps: 2_628_000,
	Priority:     2,
}

// Quality480p 480p 标清
var Quality480p = QualityLevel{
	Name:         "480p",
	Width:        854,
	Height:       480,
	VideoBitrate: 1_000_000,
	AudioBitrate: 96_000,
	FPS:          25,
	BandwidthBps: 1_096_000,
	Priority:     1,
}

// Quality360p 360p 流畅
var Quality360p = QualityLevel{
	Name:         "360p",
	Width:        640,
	Height:       360,
	VideoBitrate: 500_000,
	AudioBitrate: 64_000,
	FPS:          25,
	BandwidthBps: 564_000,
	Priority:     0,
}

// DefaultQualityLevels 默认质量等级列表（从低到高排序）
func DefaultQualityLevels() []QualityLevel {
	levels := []QualityLevel{
		Quality360p,
		Quality480p,
		Quality720p,
		Quality1080p,
	}
	SortQualityLevels(levels)
	return levels
}

// SortQualityLevels 按带宽从低到高排序质量等级
func SortQualityLevels(levels []QualityLevel) {
	sort.Slice(levels, func(i, j int) bool {
		return levels[i].BandwidthBps < levels[j].BandwidthBps
	})
}

// SortQualityLevelsByPriority 按优先级从高到低排序
func SortQualityLevelsByPriority(levels []QualityLevel) {
	sort.Slice(levels, func(i, j int) bool {
		return levels[i].Priority > levels[j].Priority
	})
}

// GetQualityByName 根据名称获取质量等级
func GetQualityByName(name string) (QualityLevel, bool) {
	levels := DefaultQualityLevels()
	for _, level := range levels {
		if strings.EqualFold(level.Name, name) {
			return level, true
		}
	}
	return QualityLevel{}, false
}

// ParseBitrate 解析码率字符串（支持 "2.5M", "5000K" 格式）
func ParseBitrate(bitrateStr string) (int64, error) {
	bitrateStr = strings.TrimSpace(bitrateStr)
	if bitrateStr == "" {
		return 0, fmt.Errorf("empty bitrate")
	}

	suffix := strings.ToLower(bitrateStr[len(bitrateStr)-1:])
	numStr := bitrateStr[:len(bitrateStr)-1]

	var multiplier float64
	switch suffix {
	case "k":
		multiplier = 1000
	case "m":
		multiplier = 1_000_000
	case "g":
		multiplier = 1_000_000_000
	default:
		numStr = bitrateStr
		multiplier = 1
	}

	value, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid bitrate value: %s", bitrateStr)
	}

	return int64(value * multiplier), nil
}

// TotalBitrate 获取总码率（视频+音频）
func (q QualityLevel) TotalBitrate() int64 {
	return q.VideoBitrate + q.AudioBitrate
}

// String 字符串表示
func (q QualityLevel) String() string {
	return fmt.Sprintf("%s (%dx%d, %d bps)", q.Name, q.Width, q.Height, q.TotalBitrate())
}
