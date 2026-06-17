package abr

import (
	"math"
	"sort"
	"sync"
	"time"
)

// BandwidthSample 带宽采样数据
type BandwidthSample struct {
	Timestamp  time.Time
	Bytes      int64
	Duration   time.Duration
	BandwidthBps int64
}

// BandwidthEstimator 带宽估计器
type BandwidthEstimator struct {
	mu       sync.RWMutex
	config   *Config
	samples  []BandwidthSample
	window   time.Duration
}

// NewBandwidthEstimator 创建带宽估计器
func NewBandwidthEstimator(config *Config) *BandwidthEstimator {
	return &BandwidthEstimator{
		config:  config,
		samples: make([]BandwidthSample, 0, config.MaxBandwidthSamples),
		window:  config.BandwidthWindow,
	}
}

// AddSample 添加带宽采样
func (e *BandwidthEstimator) AddSample(bytes int64, duration time.Duration) {
	if duration <= 0 || bytes <= 0 {
		return
	}

	bandwidthBps := int64(float64(bytes) * 8 / duration.Seconds())

	e.mu.Lock()
	defer e.mu.Unlock()

	sample := BandwidthSample{
		Timestamp:    time.Now(),
		Bytes:        bytes,
		Duration:     duration,
		BandwidthBps: bandwidthBps,
	}

	e.samples = append(e.samples, sample)

	if len(e.samples) > e.config.MaxBandwidthSamples {
		e.samples = e.samples[len(e.samples)-e.config.MaxBandwidthSamples:]
	}

	e.pruneOldSamples()
}

// pruneOldSamples 清理过期样本
func (e *BandwidthEstimator) pruneOldSamples() {
	cutoff := time.Now().Add(-e.window)
	validIdx := 0
	for i, s := range e.samples {
		if s.Timestamp.After(cutoff) {
			validIdx = i
			break
		}
	}
	if validIdx > 0 {
		e.samples = e.samples[validIdx:]
	}
}

// Estimate 估计当前带宽（bps）
// 使用加权移动平均，近期样本权重更高
func (e *BandwidthEstimator) Estimate() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if len(e.samples) < e.config.MinBandwidthSamples {
		return 0
	}

	return e.weightedMovingAverage()
}

// EstimateWithConfidence 估计带宽并返回置信度(0-1)
func (e *BandwidthEstimator) EstimateWithConfidence() (int64, float64) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	sampleCount := len(e.samples)
	if sampleCount < e.config.MinBandwidthSamples {
		return 0, 0
	}

	confidence := math.Min(float64(sampleCount)/float64(e.config.MinBandwidthSamples), 1.0)
	bandwidth := e.weightedMovingAverage()

	return bandwidth, confidence
}

// weightedMovingAverage 加权移动平均
func (e *BandwidthEstimator) weightedMovingAverage() int64 {
	n := len(e.samples)
	if n == 0 {
		return 0
	}

	var totalWeight float64
	var weightedSum float64

	for i, sample := range e.samples {
		weight := float64(i+1) / float64(n*(n+1)/2)
		weightedSum += float64(sample.BandwidthBps) * weight
		totalWeight += weight
	}

	if totalWeight == 0 {
		return 0
	}

	return int64(weightedSum / totalWeight)
}

// Median 获取带宽中位数
func (e *BandwidthEstimator) Median() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if len(e.samples) == 0 {
		return 0
	}

	bandwidths := make([]int64, len(e.samples))
	for i, s := range e.samples {
		bandwidths[i] = s.BandwidthBps
	}

	sort.Slice(bandwidths, func(i, j int) bool {
		return bandwidths[i] < bandwidths[j]
	})

	mid := len(bandwidths) / 2
	if len(bandwidths)%2 == 0 {
		return (bandwidths[mid-1] + bandwidths[mid]) / 2
	}
	return bandwidths[mid]
}

// Percentile 获取带宽百分位数
func (e *BandwidthEstimator) Percentile(p float64) int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if len(e.samples) == 0 {
		return 0
	}

	bandwidths := make([]int64, len(e.samples))
	for i, s := range e.samples {
		bandwidths[i] = s.BandwidthBps
	}

	sort.Slice(bandwidths, func(i, j int) bool {
		return bandwidths[i] < bandwidths[j]
	})

	idx := int(float64(len(bandwidths)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(bandwidths) {
		idx = len(bandwidths) - 1
	}
	return bandwidths[idx]
}

// SampleCount 获取样本数量
func (e *BandwidthEstimator) SampleCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.samples)
}

// Clear 清空样本
func (e *BandwidthEstimator) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples = e.samples[:0]
}

// GetSamples 获取所有样本
func (e *BandwidthEstimator) GetSamples() []BandwidthSample {
	e.mu.RLock()
	defer e.mu.RUnlock()

	samples := make([]BandwidthSample, len(e.samples))
	copy(samples, e.samples)
	return samples
}

// Stats 获取带宽统计信息
type BandwidthStats struct {
	Estimate     int64
	Median       int64
	Percentile10 int64
	Percentile90 int64
	Mean         int64
	Min          int64
	Max          int64
	StdDev       int64
	SampleCount  int
}

// GetStats 获取统计信息
func (e *BandwidthEstimator) GetStats() BandwidthStats {
	e.mu.RLock()
	defer e.mu.RUnlock()

	stats := BandwidthStats{
		SampleCount: len(e.samples),
	}

	if stats.SampleCount == 0 {
		return stats
	}

	bandwidths := make([]int64, len(e.samples))
	var sum int64
	for i, s := range e.samples {
		bandwidths[i] = s.BandwidthBps
		sum += s.BandwidthBps
	}

	sort.Slice(bandwidths, func(i, j int) bool {
		return bandwidths[i] < bandwidths[j]
	})

	stats.Min = bandwidths[0]
	stats.Max = bandwidths[len(bandwidths)-1]
	stats.Mean = sum / int64(len(bandwidths))
	stats.Median = e.Median()

	p10Idx := int(float64(len(bandwidths)-1) * 0.1)
	p90Idx := int(float64(len(bandwidths)-1) * 0.9)
	stats.Percentile10 = bandwidths[p10Idx]
	stats.Percentile90 = bandwidths[p90Idx]

	var varianceSum float64
	for _, b := range bandwidths {
		diff := float64(b) - float64(stats.Mean)
		varianceSum += diff * diff
	}
	stats.StdDev = int64(math.Sqrt(varianceSum / float64(len(bandwidths))))
	stats.Estimate = e.weightedMovingAverage()

	return stats
}
