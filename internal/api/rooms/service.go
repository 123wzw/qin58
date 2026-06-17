package rooms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"live-platform/internal/models"
)

type RoomService struct {
	repo *RoomRepository
}

func NewRoomService(repo *RoomRepository) *RoomService {
	return &RoomService{
		repo: repo,
	}
}

type CreateRoomRequest struct {
	Title       string `json:"title" binding:"required,max=255"`
	Description string `json:"description" binding:"max=1000"`
	OwnerID     string `json:"owner_id" binding:"required"`
	OwnerName   string `json:"owner_name"`
	CoverURL    string `json:"cover_url"`
	MaxViewers  int    `json:"max_viewers" binding:"min=0"`
	IsRecorded  bool   `json:"is_recorded"`
}

func (s *RoomService) CreateRoom(ctx context.Context, req *CreateRoomRequest) (*models.Room, error) {
	roomID := generateRoomID(req.OwnerID)

	room := &models.Room{
		RoomID:      roomID,
		Title:       req.Title,
		Description: req.Description,
		OwnerID:     req.OwnerID,
		OwnerName:   req.OwnerName,
		Status:      models.RoomStatusIdle,
		CoverURL:    req.CoverURL,
		MaxViewers:  req.MaxViewers,
		IsRecorded:  req.IsRecorded,
	}

	err := s.repo.Create(ctx, room)
	if err != nil {
		return nil, fmt.Errorf("创建房间失败: %w", err)
	}

	_, err = s.generateStreamKey(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("生成推流密钥失败: %w", err)
	}

	return room, nil
}

func (s *RoomService) GetRoom(ctx context.Context, roomID string) (*models.Room, error) {
	room, err := s.repo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("获取房间信息失败: %w", err)
	}
	return room, nil
}

func (s *RoomService) ListRooms(ctx context.Context, query RoomListQuery) ([]*models.Room, int64, error) {
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.PageSize <= 0 || query.PageSize > 100 {
		query.PageSize = 20
	}

	rooms, total, err := s.repo.List(ctx, query)
	if err != nil {
		return nil, 0, fmt.Errorf("获取房间列表失败: %w", err)
	}
	return rooms, total, nil
}

type UpdateRoomRequest struct {
	Title       *string `json:"title" binding:"omitempty,max=255"`
	Description *string `json:"description" binding:"omitempty,max=1000"`
	CoverURL    *string `json:"cover_url"`
	MaxViewers  *int    `json:"max_viewers" binding:"omitempty,min=0"`
	IsRecorded  *bool   `json:"is_recorded"`
}

func (s *RoomService) UpdateRoom(ctx context.Context, roomID string, req *UpdateRoomRequest) (*models.Room, error) {
	room, err := s.repo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("房间不存在: %w", err)
	}

	if req.Title != nil {
		room.Title = *req.Title
	}
	if req.Description != nil {
		room.Description = *req.Description
	}
	if req.CoverURL != nil {
		room.CoverURL = *req.CoverURL
	}
	if req.MaxViewers != nil {
		room.MaxViewers = *req.MaxViewers
	}
	if req.IsRecorded != nil {
		room.IsRecorded = *req.IsRecorded
	}

	err = s.repo.Update(ctx, room)
	if err != nil {
		return nil, fmt.Errorf("更新房间失败: %w", err)
	}

	return room, nil
}

func (s *RoomService) DeleteRoom(ctx context.Context, roomID string) error {
	_, err := s.repo.GetByRoomID(ctx, roomID)
	if err != nil {
		return fmt.Errorf("房间不存在: %w", err)
	}

	err = s.repo.Delete(ctx, roomID)
	if err != nil {
		return fmt.Errorf("删除房间失败: %w", err)
	}
	return nil
}

func (s *RoomService) StartLive(ctx context.Context, roomID string) (*models.StreamSession, error) {
	room, err := s.repo.GetByRoomID(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("房间不存在: %w", err)
	}

	if room.Status == models.RoomStatusLive {
		return nil, errors.New("房间已在直播中")
	}

	session, err := s.repo.GetActiveStreamSession(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("获取流会话失败: %w", err)
	}

	if session == nil {
		session, err = s.generateStreamKey(ctx, roomID)
		if err != nil {
			return nil, fmt.Errorf("生成推流密钥失败: %w", err)
		}
	}

	now := time.Now()
	err = s.repo.UpdateStatus(ctx, roomID, models.RoomStatusLive, &now, nil)
	if err != nil {
		return nil, fmt.Errorf("更新房间状态失败: %w", err)
	}

	err = s.repo.UpdateStreamSessionStatus(ctx, session.SessionID, models.StreamSessionStatusActive, &now)
	if err != nil {
		return nil, fmt.Errorf("更新流会话状态失败: %w", err)
	}

	room.Status = models.RoomStatusLive
	room.StartedAt = &now

	return session, nil
}

func (s *RoomService) EndLive(ctx context.Context, roomID string) error {
	room, err := s.repo.GetByRoomID(ctx, roomID)
	if err != nil {
		return fmt.Errorf("房间不存在: %w", err)
	}

	if room.Status != models.RoomStatusLive {
		return errors.New("房间未在直播中")
	}

	session, err := s.repo.GetActiveStreamSession(ctx, roomID)
	if err != nil {
		return fmt.Errorf("获取流会话失败: %w", err)
	}

	now := time.Now()
	err = s.repo.UpdateStatus(ctx, roomID, models.RoomStatusEnded, nil, &now)
	if err != nil {
		return fmt.Errorf("更新房间状态失败: %w", err)
	}

	if session != nil {
		err = s.repo.EndStreamSession(ctx, session.SessionID, now)
		if err != nil {
			return fmt.Errorf("结束流会话失败: %w", err)
		}
	}

	return nil
}

func (s *RoomService) GetStreamKey(ctx context.Context, roomID string) (string, error) {
	session, err := s.repo.GetActiveStreamSession(ctx, roomID)
	if err != nil {
		return "", fmt.Errorf("获取流会话失败: %w", err)
	}

	if session == nil {
		session, err = s.generateStreamKey(ctx, roomID)
		if err != nil {
			return "", fmt.Errorf("生成推流密钥失败: %w", err)
		}
	}

	return session.StreamKey, nil
}

func (s *RoomService) generateStreamKey(ctx context.Context, roomID string) (*models.StreamSession, error) {
	existing, err := s.repo.GetActiveStreamSession(ctx, roomID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	sessionID := uuid.New().String()
	streamKey := generateStreamKey(roomID, sessionID)

	session := &models.StreamSession{
		RoomID:    roomID,
		SessionID: sessionID,
		StreamKey: streamKey,
		Status:    models.StreamSessionStatusWaiting,
	}

	err = s.repo.CreateStreamSession(ctx, session)
	if err != nil {
		return nil, err
	}

	return session, nil
}

func generateRoomID(ownerID string) string {
	hash := sha256.Sum256([]byte(ownerID + time.Now().String()))
	return "room_" + hex.EncodeToString(hash[:])[:16]
}

func generateStreamKey(roomID, sessionID string) string {
	hash := sha256.Sum256([]byte(roomID + sessionID + time.Now().String()))
	return "sk_" + hex.EncodeToString(hash[:])[:32]
}
