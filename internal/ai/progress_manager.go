package ai

import (
	"fmt"
	"sync"

	"go.uber.org/zap"

	"live-platform/internal/logger"
)

// ProgressEvent 进度事件
type ProgressEvent struct {
	TaskID   string      `json:"task_id"`
	Progress int         `json:"progress"`
	Message  string      `json:"message"`
	Status   string      `json:"status"`
	Data     interface{} `json:"data,omitempty"`
}

// ProgressManager 进度推送管理器
type ProgressManager struct {
	subscribers map[string][]chan ProgressEvent
	mu          sync.RWMutex
}

var (
	defaultProgressManager *ProgressManager
	progressManagerOnce    sync.Once
)

// NewProgressManager 创建进度推送管理器
func NewProgressManager() *ProgressManager {
	return &ProgressManager{
		subscribers: make(map[string][]chan ProgressEvent),
	}
}

// GetProgressManager 获取单例进度推送管理器
func GetProgressManager() *ProgressManager {
	progressManagerOnce.Do(func() {
		defaultProgressManager = NewProgressManager()
	})
	return defaultProgressManager
}

// Subscribe 订阅指定任务的进度事件
func (pm *ProgressManager) Subscribe(taskID string) chan ProgressEvent {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	ch := make(chan ProgressEvent, 100)
	if _, exists := pm.subscribers[taskID]; !exists {
		pm.subscribers[taskID] = make([]chan ProgressEvent, 0)
	}
	pm.subscribers[taskID] = append(pm.subscribers[taskID], ch)

	logger.Debug("新的进度订阅",
		zap.String("task_id", taskID),
		zap.Int("subscriber_count", len(pm.subscribers[taskID])),
	)

	return ch
}

// Publish 发布进度事件到所有订阅者
func (pm *ProgressManager) Publish(taskID string, event ProgressEvent) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	subscribers, exists := pm.subscribers[taskID]
	if !exists {
		return
	}

	logger.Debug("发布进度事件",
		zap.String("task_id", taskID),
		zap.String("status", event.Status),
		zap.Int("progress", event.Progress),
		zap.Int("subscriber_count", len(subscribers)),
	)

	for _, ch := range subscribers {
		select {
		case ch <- event:
		default:
			logger.Warn("进度事件通道已满，丢弃事件",
				zap.String("task_id", taskID),
				zap.String("status", event.Status),
			)
		}
	}
}

// Unsubscribe 取消订阅
func (pm *ProgressManager) Unsubscribe(taskID string, ch chan ProgressEvent) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	subscribers, exists := pm.subscribers[taskID]
	if !exists {
		return
	}

	for i, subscriber := range subscribers {
		if subscriber == ch {
			close(ch)
			pm.subscribers[taskID] = append(subscribers[:i], subscribers[i+1:]...)
			break
		}
	}

	if len(pm.subscribers[taskID]) == 0 {
		delete(pm.subscribers, taskID)
	}

	logger.Debug("取消进度订阅",
		zap.String("task_id", taskID),
		zap.Int("remaining_subscribers", len(pm.subscribers[taskID])),
	)
}

// Cleanup 清理指定任务的所有订阅
func (pm *ProgressManager) Cleanup(taskID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	subscribers, exists := pm.subscribers[taskID]
	if !exists {
		return
	}

	for _, ch := range subscribers {
		close(ch)
	}

	delete(pm.subscribers, taskID)

	logger.Debug("清理任务订阅",
		zap.String("task_id", taskID),
		zap.Int("cleaned_count", len(subscribers)),
	)
}

// formatTime 格式化时间戳为 mm:ss 或 hh:mm:ss
func formatTime(sec int) string {
	if sec < 0 {
		sec = 0
	}

	hours := sec / 3600
	minutes := (sec % 3600) / 60
	seconds := sec % 60

	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}
