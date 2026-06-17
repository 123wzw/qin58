package abr

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"live-platform/internal/logger"
	"live-platform/internal/models"
)

// ABRController ABR控制器
type ABRController struct {
	mu           sync.RWMutex
	config       *Config
	qualityLevels []QualityLevel
	userStates   map[string]*UserABRState
	repository   *Repository
}

// NewABRController 创建新的ABR控制器
func NewABRController(config *Config, qualityLevels []QualityLevel) *ABRController {
	if qualityLevels == nil {
		qualityLevels = DefaultQualityLevels()
	}
	SortQualityLevels(qualityLevels)

	return &ABRController{
		config:        config,
		qualityLevels: qualityLevels,
		userStates:    make(map[string]*UserABRState),
		repository:    NewRepository(),
	}
}

// Start 启动ABR控制器
func (c *ABRController) Start() {
	logger.Info("ABR控制器已启动",
		zap.Int("quality_levels", len(c.qualityLevels)),
		zap.Bool("enabled", c.config.EnableABR),
	)
}

// Stop 停止ABR控制器
func (c *ABRController) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.userStates = make(map[string]*UserABRState)
	logger.Info("ABR控制器已停止")
}

// GetOrCreateUserState 获取或创建用户ABR状态
func (c *ABRController) GetOrCreateUserState(viewerID, roomID string, initialQuality string) (*UserABRState, error) {
	userKey := fmt.Sprintf("%s:%s", roomID, viewerID)

	c.mu.RLock()
	state, exists := c.userStates[userKey]
	c.mu.RUnlock()

	if exists {
		return state, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if state, exists = c.userStates[userKey]; exists {
		return state, nil
	}

	quality, ok := GetQualityByName(initialQuality)
	if !ok {
		quality = c.qualityLevels[0]
	}

	state = NewUserABRState(viewerID, roomID, quality, c.config)
	c.userStates[userKey] = state

	logger.Debug("创建用户ABR状态",
		zap.String("viewer_id", viewerID),
		zap.String("room_id", roomID),
		zap.String("initial_quality", quality.Name),
	)

	return state, nil
}

// RemoveUserState 移除用户状态
func (c *ABRController) RemoveUserState(viewerID, roomID string) {
	userKey := fmt.Sprintf("%s:%s", roomID, viewerID)

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.userStates, userKey)
}

// GetUserState 获取用户状态
func (c *ABRController) GetUserState(viewerID, roomID string) (*UserABRState, bool) {
	userKey := fmt.Sprintf("%s:%s", roomID, viewerID)

	c.mu.RLock()
	defer c.mu.RUnlock()

	state, exists := c.userStates[userKey]
	return state, exists
}

// ReportBandwidth 客户端带宽上报
func (c *ABRController) ReportBandwidth(ctx context.Context, viewerID, roomID string, bytes int64, durationMs int64) error {
	if bytes <= 0 || durationMs <= 0 {
		return fmt.Errorf("invalid bandwidth report: bytes=%d, duration=%d", bytes, durationMs)
	}

	duration := time.Duration(durationMs) * time.Millisecond

	state, err := c.GetOrCreateUserState(viewerID, roomID, "auto")
	if err != nil {
		return err
	}

	state.ReportBandwidth(bytes, duration)
	return nil
}

// ReportBufferAndBandwidth 客户端上报缓冲区和带宽
func (c *ABRController) ReportBufferAndBandwidth(ctx context.Context, viewerID, roomID string,
	bufferLevel float64, bytes int64, durationMs int64) error {

	if bytes <= 0 || durationMs <= 0 {
		return fmt.Errorf("invalid bandwidth report: bytes=%d, duration=%d", bytes, durationMs)
	}

	duration := time.Duration(durationMs) * time.Millisecond

	state, err := c.GetOrCreateUserState(viewerID, roomID, "auto")
	if err != nil {
		return err
	}

	state.ReportBufferAndBandwidth(bufferLevel, bytes, duration)
	return nil
}

// MakeSwitchDecision 做出码率切换决策
func (c *ABRController) MakeSwitchDecision(ctx context.Context, viewerID, roomID string) (SwitchDecision, error) {
	state, exists := c.GetUserState(viewerID, roomID)
	if !exists {
		return SwitchDecision{}, fmt.Errorf("user state not found")
	}

	if !c.config.EnableABR {
		return SwitchDecision{
			ShouldSwitch: false,
			FromQuality:  state.GetCurrentQuality(),
			ToQuality:    state.GetCurrentQuality(),
			Reason:       "ABR disabled",
		}, nil
	}

	if !state.CanSwitch(c.config.SwitchCooldown) {
		return SwitchDecision{
			ShouldSwitch: false,
			FromQuality:  state.GetCurrentQuality(),
			ToQuality:    state.GetCurrentQuality(),
			Reason:       "switch cooldown",
		}, nil
	}

	recentSwitches := state.GetRecentSwitchCount(time.Hour)
	if recentSwitches >= c.config.MaxSwitchPerHour {
		return SwitchDecision{
			ShouldSwitch: false,
			FromQuality:  state.GetCurrentQuality(),
			ToQuality:    state.GetCurrentQuality(),
			Reason:       "too many switches per hour",
		}, nil
	}

	bandwidth := state.GetBandwidthEstimate()
	bufferLevel := state.GetBufferLevel()
	currentQuality := state.GetCurrentQuality()

	if bandwidth == 0 {
		return SwitchDecision{
			ShouldSwitch: false,
			FromQuality:  currentQuality,
			ToQuality:    currentQuality,
			Reason:       "insufficient bandwidth samples",
			BandwidthBps: bandwidth,
			BufferLevel:  bufferLevel,
		}, nil
	}

	targetQuality := c.selectOptimalQuality(bandwidth, bufferLevel, currentQuality)

	if targetQuality.Name == currentQuality.Name {
		return SwitchDecision{
			ShouldSwitch: false,
			FromQuality:  currentQuality,
			ToQuality:    currentQuality,
			Reason:       "current quality is optimal",
			BandwidthBps: bandwidth,
			BufferLevel:  bufferLevel,
		}, nil
	}

	reason := c.getSwitchReason(currentQuality, targetQuality, bandwidth, bufferLevel)

	return SwitchDecision{
		ShouldSwitch: true,
		FromQuality:  currentQuality,
		ToQuality:    targetQuality,
		Reason:       reason,
		BandwidthBps: bandwidth,
		BufferLevel:  bufferLevel,
	}, nil
}

// selectOptimalQuality 选择最佳质量等级
func (c *ABRController) selectOptimalQuality(bandwidth int64, bufferLevel float64, currentQuality QualityLevel) QualityLevel {
	var targetQuality QualityLevel
	foundCurrent := false

	for _, quality := range c.qualityLevels {
		if quality.Name == currentQuality.Name {
			foundCurrent = true
			targetQuality = quality
			continue
		}

		effectiveBandwidth := float64(bandwidth)

		if !foundCurrent {
			effectiveBandwidth /= c.config.HysteresisFactor
		} else {
			effectiveBandwidth *= c.config.HysteresisFactor
		}

		requiredBandwidth := float64(quality.TotalBitrate())

		if !foundCurrent {
			if effectiveBandwidth >= requiredBandwidth*c.config.UpSwitchThreshold {
				targetQuality = quality
			}
		} else {
			if effectiveBandwidth < requiredBandwidth*c.config.DownSwitchThreshold {
				return quality
			}
			targetQuality = quality
		}
	}

	if bufferLevel < c.config.MinBufferLevel {
		for i, q := range c.qualityLevels {
			if q.Name == targetQuality.Name && i > 0 {
				return c.qualityLevels[i-1]
			}
		}
	}

	if bufferLevel > c.config.OptimalBufferLevel {
		for i, q := range c.qualityLevels {
			if q.Name == targetQuality.Name && i < len(c.qualityLevels)-1 {
				next := c.qualityLevels[i+1]
				if float64(bandwidth) >= float64(next.TotalBitrate())*c.config.UpSwitchThreshold {
					return next
				}
			}
		}
	}

	return targetQuality
}

// getSwitchReason 获取切换原因
func (c *ABRController) getSwitchReason(from, to QualityLevel, bandwidth int64, bufferLevel float64) string {
	fromIdx := -1
	toIdx := -1
	for i, q := range c.qualityLevels {
		if q.Name == from.Name {
			fromIdx = i
		}
		if q.Name == to.Name {
			toIdx = i
		}
	}

	if toIdx > fromIdx {
		if bufferLevel > c.config.OptimalBufferLevel {
			return "buffer full, upgrade quality"
		}
		return "bandwidth sufficient, upgrade quality"
	}

	if toIdx < fromIdx {
		if bufferLevel < c.config.MinBufferLevel {
			return "buffer low, downgrade quality"
		}
		return "bandwidth insufficient, downgrade quality"
	}

	return "quality adjustment"
}

// ExecuteSwitch 执行码率切换
func (c *ABRController) ExecuteSwitch(ctx context.Context, viewerID, roomID string, viewSessionID *int64) (SwitchDecision, error) {
	decision, err := c.MakeSwitchDecision(ctx, viewerID, roomID)
	if err != nil {
		return decision, err
	}

	if !decision.ShouldSwitch {
		return decision, nil
	}

	state, exists := c.GetUserState(viewerID, roomID)
	if !exists {
		return decision, fmt.Errorf("user state not found")
	}

	state.RecordSwitch(decision.FromQuality, decision.ToQuality, decision.Reason, decision.BandwidthBps, decision.BufferLevel)

	log := &models.QualitySwitchLog{
		ViewSessionID: viewSessionID,
		ViewerID:      viewerID,
		RoomID:        roomID,
		FromQuality:   decision.FromQuality.Name,
		ToQuality:     decision.ToQuality.Name,
		Reason:        decision.Reason,
		BandwidthBps:  decision.BandwidthBps,
		BufferLevel:   decision.BufferLevel,
		CreatedAt:     time.Now(),
	}

	if err := c.repository.SaveSwitchLog(ctx, log); err != nil {
		logger.Error("保存切换日志失败",
			zap.Error(err),
			zap.String("viewer_id", viewerID),
			zap.String("room_id", roomID),
		)
	}

	logger.Info("码率切换",
		zap.String("viewer_id", viewerID),
		zap.String("room_id", roomID),
		zap.String("from", decision.FromQuality.Name),
		zap.String("to", decision.ToQuality.Name),
		zap.String("reason", decision.Reason),
		zap.Int64("bandwidth_bps", decision.BandwidthBps),
		zap.Float64("buffer_level", decision.BufferLevel),
	)

	return decision, nil
}

// SetViewSessionID 设置观看会话ID
func (c *ABRController) SetViewSessionID(viewerID, roomID string, sessionID int64) {
	state, exists := c.GetUserState(viewerID, roomID)
	if !exists {
		return
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	state.ViewSessionID = &sessionID
}

// ListUserStates 列出所有用户状态
func (c *ABRController) ListUserStates() []UserState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	states := make([]UserState, 0, len(c.userStates))
	for _, state := range c.userStates {
		states = append(states, state.GetState())
	}
	return states
}

// GetRoomUserStates 获取房间内所有用户状态
func (c *ABRController) GetRoomUserStates(roomID string) []UserState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	states := make([]UserState, 0)
	for _, state := range c.userStates {
		if state.RoomID == roomID {
			states = append(states, state.GetState())
		}
	}
	return states
}

// GetQualityLevels 获取所有质量等级
func (c *ABRController) GetQualityLevels() []QualityLevel {
	return c.qualityLevels
}

// GetConfig 获取配置
func (c *ABRController) GetConfig() *Config {
	return c.config
}
