package stats

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"live-platform/internal/models"
	rooms "live-platform/internal/api/rooms"
)

type StatsService struct {
	repo     *StatsRepository
	roomRepo *rooms.RoomRepository
}

func NewStatsService(repo *StatsRepository, roomRepo *rooms.RoomRepository) *StatsService {
	return &StatsService{
		repo:     repo,
		roomRepo: roomRepo,
	}
}

type JoinViewRequest struct {
	RoomID     string `json:"room_id" binding:"required"`
	ViewerID   string `json:"viewer_id" binding:"required"`
	ViewerName string `json:"viewer_name"`
	ViewerIP   string `json:"viewer_ip"`
	Protocol   string `json:"protocol" binding:"required,oneof=hls dash flv"`
	Quality    string `json:"quality"`
	UserAgent  string `json:"user_agent"`
}

func (s *StatsService) ViewerJoin(ctx context.Context, req *JoinViewRequest) (*models.ViewSession, error) {
	room, err := s.roomRepo.GetByRoomID(ctx, req.RoomID)
	if err != nil {
		return nil, fmt.Errorf("房间不存在: %w", err)
	}

	if room.Status != models.RoomStatusLive {
		return nil, errors.New("房间未在直播中")
	}

	if room.MaxViewers > 0 {
		_, currentCount, err := s.repo.GetCurrentViewers(ctx, req.RoomID)
		if err != nil {
			return nil, fmt.Errorf("获取当前观看人数失败: %w", err)
		}
		if currentCount >= int64(room.MaxViewers) {
			return nil, errors.New("房间观看人数已满")
		}
	}

	existing, err := s.repo.GetActiveViewSession(ctx, req.RoomID, req.ViewerID)
	if err == nil && existing != nil {
		return existing, nil
	}
	if err != nil && err != pgx.ErrNoRows {
		return nil, fmt.Errorf("检查观看会话失败: %w", err)
	}

	activeSession, err := s.roomRepo.GetActiveStreamSession(ctx, req.RoomID)
	if err != nil {
		return nil, fmt.Errorf("获取直播会话失败: %w", err)
	}
	if activeSession == nil {
		return nil, errors.New("没有活跃的直播会话")
	}

	if req.Quality == "" {
		req.Quality = "auto"
	}

	session := &models.ViewSession{
		RoomID:         req.RoomID,
		SessionID:      activeSession.SessionID,
		ViewerID:       req.ViewerID,
		ViewerName:     req.ViewerName,
		ViewerIP:       req.ViewerIP,
		Protocol:       req.Protocol,
		InitialQuality: req.Quality,
		CurrentQuality: req.Quality,
		UserAgent:      req.UserAgent,
	}

	err = s.repo.CreateViewSession(ctx, session)
	if err != nil {
		return nil, fmt.Errorf("创建观看会话失败: %w", err)
	}

	go s.updateViewerCount(req.RoomID, activeSession.SessionID)

	return session, nil
}

type HeartbeatRequest struct {
	RoomID     string `json:"room_id" binding:"required"`
	ViewerID   string `json:"viewer_id" binding:"required"`
	Quality    string `json:"quality"`
	Duration   int    `json:"duration" binding:"min=1"`
}

func (s *StatsService) ViewerHeartbeat(ctx context.Context, req *HeartbeatRequest) error {
	session, err := s.repo.GetActiveViewSession(ctx, req.RoomID, req.ViewerID)
	if err != nil {
		return fmt.Errorf("观看会话不存在: %w", err)
	}

	quality := session.CurrentQuality
	if req.Quality != "" && req.Quality != session.CurrentQuality {
		go s.recordQualitySwitch(session, req.Quality, "manual")
		quality = req.Quality
	}

	err = s.repo.UpdateViewSessionHeartbeat(ctx, session.ID, quality, req.Duration)
	if err != nil {
		return fmt.Errorf("更新心跳失败: %w", err)
	}

	return nil
}

type LeaveViewRequest struct {
	RoomID   string `json:"room_id" binding:"required"`
	ViewerID string `json:"viewer_id" binding:"required"`
}

func (s *StatsService) ViewerLeave(ctx context.Context, req *LeaveViewRequest) error {
	session, err := s.repo.GetActiveViewSession(ctx, req.RoomID, req.ViewerID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return fmt.Errorf("观看会话不存在: %w", err)
	}

	now := time.Now()
	err = s.repo.EndViewSession(ctx, session.ID, now)
	if err != nil {
		return fmt.Errorf("结束观看会话失败: %w", err)
	}

	activeSession, err := s.roomRepo.GetActiveStreamSession(ctx, req.RoomID)
	if err == nil && activeSession != nil {
		go s.updateViewerCount(req.RoomID, activeSession.SessionID)
	}

	go s.aggregateDailyStats(req.RoomID)

	return nil
}

func (s *StatsService) GetCurrentStats(ctx context.Context, roomID string) (*CurrentStats, error) {
	_, err := s.roomRepo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("房间不存在: %w", err)
	}

	stats, err := s.repo.GetCurrentStats(ctx, roomID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return &CurrentStats{
				ViewerCount: 0,
				PeakViewers: 0,
				TotalDuration: 0,
				AvgWatchTime: 0,
			}, nil
		}
		return nil, fmt.Errorf("获取当前统计失败: %w", err)
	}

	return stats, nil
}

func (s *StatsService) GetDailyStats(ctx context.Context, roomID string, days int) ([]*models.DailyStats, error) {
	_, err := s.roomRepo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("房间不存在: %w", err)
	}

	if days <= 0 {
		days = 7
	}
	if days > 365 {
		days = 365
	}

	endDate := time.Now()
	startDate := endDate.AddDate(0, 0, -days+1)

	stats, err := s.repo.GetDailyStats(ctx, roomID, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("获取日统计失败: %w", err)
	}

	return stats, nil
}

func (s *StatsService) GetCurrentViewers(ctx context.Context, roomID string, page, pageSize int) ([]*models.ViewSession, int64, error) {
	_, err := s.roomRepo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, 0, fmt.Errorf("房间不存在: %w", err)
	}

	viewers, total, err := s.repo.GetCurrentViewers(ctx, roomID)
	if err != nil {
		return nil, 0, fmt.Errorf("获取当前观看者列表失败: %w", err)
	}

	start := (page - 1) * pageSize
	end := start + pageSize
	if start > len(viewers) {
		return []*models.ViewSession{}, total, nil
	}
	if end > len(viewers) {
		end = len(viewers)
	}

	return viewers[start:end], total, nil
}

func (s *StatsService) GetQualitySwitchLogs(ctx context.Context, query QualitySwitchQuery) ([]*models.QualitySwitchLog, int64, error) {
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.PageSize <= 0 || query.PageSize > 100 {
		query.PageSize = 20
	}

	logs, total, err := s.repo.GetQualitySwitchLogs(ctx, query)
	if err != nil {
		return nil, 0, fmt.Errorf("获取码率切换日志失败: %w", err)
	}

	return logs, total, nil
}

func (s *StatsService) GetOverviewStats(ctx context.Context) (*OverviewStats, error) {
	stats, err := s.repo.GetOverviewStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取系统概览统计失败: %w", err)
	}
	return stats, nil
}

func (s *StatsService) updateViewerCount(roomID, sessionID string) {
	ctx := context.Background()
	_, count, err := s.repo.GetCurrentViewers(ctx, roomID)
	if err != nil {
		return
	}

	_ = s.repo.UpdateStreamSessionViewerCount(ctx, sessionID, int(count), int(count))
}

func (s *StatsService) recordQualitySwitch(session *models.ViewSession, toQuality, reason string) {
	ctx := context.Background()

	log := &models.QualitySwitchLog{
		ViewSessionID: &session.ID,
		ViewerID:      session.ViewerID,
		RoomID:        session.RoomID,
		FromQuality:   session.CurrentQuality,
		ToQuality:     toQuality,
		Reason:        reason,
	}

	_ = s.repo.CreateQualitySwitchLog(ctx, log)
}

func (s *StatsService) aggregateDailyStats(roomID string) {
	ctx := context.Background()
	today := time.Now()
	_ = s.repo.UpsertDailyStats(ctx, roomID, today)
}

func generateViewerID() string {
	return "viewer_" + uuid.New().String()[:16]
}
