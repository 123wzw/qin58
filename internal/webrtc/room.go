package webrtc

import (
	"errors"
	"sync"
	"time"

	"github.com/pion/webrtc/v3"
	"go.uber.org/zap"
)

type Room struct {
	mu           sync.RWMutex
	id           string
	peers        map[string]*PeerConnection
	config       *Config
	webrtcAPI    *webrtc.API
	forwarderMgr *ForwarderManager
	logger       *zap.Logger
	createdAt    time.Time
	lastActiveAt time.Time
	onPublisherReconnected func(roomID string)
}

func NewRoom(roomID string, config *Config, api *webrtc.API,
	forwarderMgr *ForwarderManager, logger *zap.Logger) *Room {

	return &Room{
		id:           roomID,
		peers:        make(map[string]*PeerConnection),
		config:       config,
		webrtcAPI:    api,
		forwarderMgr: forwarderMgr,
		logger:       logger,
		createdAt:    time.Now(),
		lastActiveAt: time.Now(),
	}
}

func (r *Room) ID() string {
	return r.id
}

func (r *Room) PeerCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.peers)
}

func (r *Room) HasPublisher() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.peers {
		if p.HasVideoTrack() || p.HasAudioTrack() {
			return true
		}
	}
	return false
}

func (r *Room) AddPeer() (*PeerConnection, error) {
	r.mu.Lock()

	if len(r.peers) >= r.config.MaxRoomSize {
		r.mu.Unlock()
		return nil, errors.New("room is full")
	}

	hasExistingPublisher := false
	for _, p := range r.peers {
		if p.HasVideoTrack() || p.HasAudioTrack() {
			hasExistingPublisher = true
			break
		}
	}

	peer, err := NewPeerConnection(r.id, r.config, r.webrtcAPI, r.forwarderMgr, r.logger)
	if err != nil {
		r.mu.Unlock()
		return nil, err
	}

	peer.SetOnClosed(func(peerID string) {
		r.removePeer(peerID)
	})

	roomID := r.id
	roomLog := r.logger
	reconnectCB := r.onPublisherReconnected

	peer.SetOnFirstTrack(func(pRoomID string, peerID string) {
		if hasExistingPublisher {
			roomLog.Info("publisher reconnected - triggering reset",
				zap.String("room_id", pRoomID),
				zap.String("new_peer_id", peerID),
			)
			if reconnectCB != nil {
				go reconnectCB(roomID)
			}
		}
	})

	r.peers[peer.ID()] = peer
	r.lastActiveAt = time.Now()

	r.logger.Info("peer added to room",
		zap.String("room_id", r.id),
		zap.String("peer_id", peer.ID()),
		zap.Int("peer_count", len(r.peers)),
		zap.Bool("has_existing_publisher", hasExistingPublisher),
	)

	r.mu.Unlock()
	return peer, nil
}

func (r *Room) GetPeer(peerID string) (*PeerConnection, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	peer, ok := r.peers[peerID]
	return peer, ok
}

func (r *Room) removePeer(peerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.peers[peerID]; ok {
		delete(r.peers, peerID)
		r.lastActiveAt = time.Now()

		r.logger.Info("peer removed from room",
			zap.String("room_id", r.id),
			zap.String("peer_id", peerID),
			zap.Int("peer_count", len(r.peers)),
		)
	}
}

func (r *Room) RemovePeer(peerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	peer, ok := r.peers[peerID]
	if !ok {
		return errors.New("peer not found")
	}

	delete(r.peers, peerID)
	r.lastActiveAt = time.Now()

	_ = peer.Close()

	r.logger.Info("peer removed from room",
		zap.String("room_id", r.id),
		zap.String("peer_id", peerID),
		zap.Int("peer_count", len(r.peers)),
	)

	return nil
}

func (r *Room) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, peer := range r.peers {
		_ = peer.Close()
	}
	r.peers = make(map[string]*PeerConnection)

	r.forwarderMgr.CloseRoom(r.id)

	r.logger.Info("room closed",
		zap.String("room_id", r.id),
	)

	return nil
}

func (r *Room) IsEmpty() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.peers) == 0
}

func (r *Room) IsExpired(timeout time.Duration) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.peers) > 0 {
		return false
	}
	return time.Since(r.lastActiveAt) > timeout
}

func (r *Room) SetOnPublisherReconnected(fn func(roomID string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onPublisherReconnected = fn
}

func (r *Room) notifyPublisherReconnected() {
	r.mu.RLock()
	fn := r.onPublisherReconnected
	r.mu.RUnlock()
	if fn != nil {
		go fn(r.id)
	}
}

type RoomManager struct {
	mu           sync.RWMutex
	rooms        map[string]*Room
	config       *Config
	webrtcAPI    *webrtc.API
	forwarderMgr *ForwarderManager
	logger       *zap.Logger
	onPublisherReconnected func(roomID string)
}

func NewRoomManager(config *Config, api *webrtc.API,
	forwarderMgr *ForwarderManager, logger *zap.Logger) *RoomManager {

	return &RoomManager{
		rooms:        make(map[string]*Room),
		config:       config,
		webrtcAPI:    api,
		forwarderMgr: forwarderMgr,
		logger:       logger,
	}
}

func (rm *RoomManager) GetOrCreateRoom(roomID string) *Room {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	room, ok := rm.rooms[roomID]
	if !ok {
		room = NewRoom(roomID, rm.config, rm.webrtcAPI, rm.forwarderMgr, rm.logger)
		if rm.onPublisherReconnected != nil {
			room.SetOnPublisherReconnected(rm.onPublisherReconnected)
		}
		rm.rooms[roomID] = room
		rm.logger.Info("room created", zap.String("room_id", roomID))
	}
	return room
}

func (rm *RoomManager) SetOnPublisherReconnected(fn func(roomID string)) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	rm.onPublisherReconnected = fn

	for _, room := range rm.rooms {
		room.SetOnPublisherReconnected(fn)
	}

	rm.logger.Info("room manager publisher reconnect callback set")
}

func (rm *RoomManager) GetRoom(roomID string) (*Room, bool) {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	room, ok := rm.rooms[roomID]
	return room, ok
}

func (rm *RoomManager) RemoveRoom(roomID string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if room, ok := rm.rooms[roomID]; ok {
		_ = room.Close()
		delete(rm.rooms, roomID)
		rm.logger.Info("room removed", zap.String("room_id", roomID))
	}
}

func (rm *RoomManager) RoomCount() int {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	return len(rm.rooms)
}

func (rm *RoomManager) ListRooms() []string {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	roomIDs := make([]string, 0, len(rm.rooms))
	for id := range rm.rooms {
		roomIDs = append(roomIDs, id)
	}
	return roomIDs
}

func (rm *RoomManager) CleanupExpired() {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	now := time.Now()
	for id, room := range rm.rooms {
		room.mu.RLock()
		empty := len(room.peers) == 0
		lastActive := room.lastActiveAt
		room.mu.RUnlock()

		if empty && now.Sub(lastActive) > rm.config.IdleTimeout {
			_ = room.Close()
			delete(rm.rooms, id)
			rm.logger.Info("expired room cleaned up", zap.String("room_id", id))
		}
	}
}

func (rm *RoomManager) StartCleanupTicker() *time.Ticker {
	ticker := time.NewTicker(60 * time.Second)
	go func() {
		for range ticker.C {
			rm.CleanupExpired()
		}
	}()
	return ticker
}
