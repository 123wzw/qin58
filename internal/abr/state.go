package abr

import (
	"sync"
	"time"
)

// UserABRState 每用户的ABR状态
type UserABRState struct {
	mu                sync.RWMutex
	ViewerID          string
	RoomID            string
	ViewSessionID     *int64
	CurrentQuality    QualityLevel
	TargetQuality     QualityLevel
	BandwidthEstimator *BandwidthEstimator
	BufferLevel       float64
	LastSwitchTime    time.Time
	SwitchCount       int
	SwitchHistory     []SwitchRecord
	LastBandwidthReport time.Time
	LastBufferUpdate    time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// SwitchRecord 切换记录
type SwitchRecord struct {
	FromQuality string
	ToQuality   string
	Reason      string
	BandwidthBps int64
	BufferLevel float64
	Timestamp   time.Time
}

// SwitchDecision 切换决策
type SwitchDecision struct {
	ShouldSwitch bool
	FromQuality  QualityLevel
	ToQuality    QualityLevel
	Reason       string
	BandwidthBps int64
	BufferLevel  float64
}

// NewUserABRState 创建新的用户ABR状态
func NewUserABRState(viewerID, roomID string, initialQuality QualityLevel, config *Config) *UserABRState {
	now := time.Now()
	return &UserABRState{
		ViewerID:          viewerID,
		RoomID:            roomID,
		CurrentQuality:    initialQuality,
		TargetQuality:     initialQuality,
		BandwidthEstimator: NewBandwidthEstimator(config),
		BufferLevel:       0,
		LastSwitchTime:    now,
		SwitchCount:       0,
		SwitchHistory:     make([]SwitchRecord, 0, 32),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
}

// UpdateBufferLevel 更新缓冲区水平
func (s *UserABRState) UpdateBufferLevel(bufferLevel float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.BufferLevel = bufferLevel
	s.LastBufferUpdate = time.Now()
	s.UpdatedAt = time.Now()
}

// ReportBandwidth 上报带宽数据
func (s *UserABRState) ReportBandwidth(bytes int64, duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.BandwidthEstimator.AddSample(bytes, duration)
	s.LastBandwidthReport = time.Now()
	s.UpdatedAt = time.Now()
}

// ReportBufferAndBandwidth 同时上报缓冲区和带宽
func (s *UserABRState) ReportBufferAndBandwidth(bufferLevel float64, bytes int64, duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.BufferLevel = bufferLevel
	s.BandwidthEstimator.AddSample(bytes, duration)
	s.LastBufferUpdate = time.Now()
	s.LastBandwidthReport = time.Now()
	s.UpdatedAt = time.Now()
}

// GetBandwidthEstimate 获取当前带宽估计
func (s *UserABRState) GetBandwidthEstimate() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BandwidthEstimator.Estimate()
}

// GetBandwidthStats 获取带宽统计
func (s *UserABRState) GetBandwidthStats() BandwidthStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BandwidthEstimator.GetStats()
}

// GetCurrentQuality 获取当前质量
func (s *UserABRState) GetCurrentQuality() QualityLevel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CurrentQuality
}

// GetBufferLevel 获取缓冲区水平
func (s *UserABRState) GetBufferLevel() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BufferLevel
}

// RecordSwitch 记录切换
func (s *UserABRState) RecordSwitch(from, to QualityLevel, reason string, bandwidthBps int64, bufferLevel float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	s.CurrentQuality = to
	s.TargetQuality = to
	s.LastSwitchTime = now
	s.SwitchCount++
	s.UpdatedAt = now

	record := SwitchRecord{
		FromQuality:  from.Name,
		ToQuality:    to.Name,
		Reason:       reason,
		BandwidthBps: bandwidthBps,
		BufferLevel:  bufferLevel,
		Timestamp:    now,
	}

	s.SwitchHistory = append(s.SwitchHistory, record)

	if len(s.SwitchHistory) > 100 {
		s.SwitchHistory = s.SwitchHistory[len(s.SwitchHistory)-100:]
	}
}

// CanSwitch 检查是否可以切换（冷却时间检查）
func (s *UserABRState) CanSwitch(cooldown time.Duration) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Since(s.LastSwitchTime) >= cooldown
}

// GetRecentSwitchCount 获取近期切换次数
func (s *UserABRState) GetRecentSwitchCount(window time.Duration) int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cutoff := time.Now().Add(-window)
	count := 0
	for i := len(s.SwitchHistory) - 1; i >= 0; i-- {
		if s.SwitchHistory[i].Timestamp.After(cutoff) {
			count++
		} else {
			break
		}
	}
	return count
}

// State 状态快照
type UserState struct {
	ViewerID          string        `json:"viewer_id"`
	RoomID            string        `json:"room_id"`
	CurrentQuality    string        `json:"current_quality"`
	BandwidthEstimate int64         `json:"bandwidth_estimate"`
	BufferLevel       float64       `json:"buffer_level"`
	SwitchCount       int           `json:"switch_count"`
	LastSwitch        time.Time     `json:"last_switch"`
}

// GetState 获取状态快照
func (s *UserABRState) GetState() UserState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return UserState{
		ViewerID:          s.ViewerID,
		RoomID:            s.RoomID,
		CurrentQuality:    s.CurrentQuality.Name,
		BandwidthEstimate: s.BandwidthEstimator.Estimate(),
		BufferLevel:       s.BufferLevel,
		SwitchCount:       s.SwitchCount,
		LastSwitch:        s.LastSwitchTime,
	}
}
