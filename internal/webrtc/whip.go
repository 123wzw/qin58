package webrtc

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pion/webrtc/v3"
	"go.uber.org/zap"
)

const (
	ContentTypeSDP = "application/sdp"
)

type WHIPServer struct {
	roomMgr      *RoomManager
	config       *Config
	logger       *zap.Logger
	sessions     map[string]*WHIPSession
}

type WHIPSession struct {
	ID       string
	RoomID   string
	PeerID   string
	Resource string
}

func NewWHIPServer(roomMgr *RoomManager, config *Config, logger *zap.Logger) *WHIPServer {
	return &WHIPServer{
		roomMgr:  roomMgr,
		config:   config,
		logger:   logger,
		sessions: make(map[string]*WHIPSession),
	}
}

func (ws *WHIPServer) RegisterRoutes(router *gin.RouterGroup) {
	whipGroup := router.Group("/whip")
	{
		whipGroup.POST("/:roomId", ws.HandleOffer)
		whipGroup.PATCH("/:roomId/:sessionId", ws.HandleICECandidate)
		whipGroup.DELETE("/:roomId/:sessionId", ws.HandleTeardown)
	}
}

func (ws *WHIPServer) HandleOffer(c *gin.Context) {
	roomID := c.Param("roomId")
	if roomID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "roomId is required"})
		return
	}

	contentType := c.GetHeader("Content-Type")
	if !strings.Contains(contentType, ContentTypeSDP) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content-type must be application/sdp"})
		return
	}

	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		ws.logger.Error("failed to read request body", zap.Error(err))
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read request body"})
		return
	}
	defer c.Request.Body.Close()

	offerSDP := string(body)
	if offerSDP == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "empty SDP offer"})
		return
	}

	room := ws.roomMgr.GetOrCreateRoom(roomID)

	peer, err := room.AddPeer()
	if err != nil {
		ws.logger.Error("failed to add peer to room",
			zap.String("room_id", roomID),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	offer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP,
	}

	if err := peer.SetRemoteDescription(offer); err != nil {
		ws.logger.Error("failed to set remote description",
			zap.String("room_id", roomID),
			zap.String("peer_id", peer.ID()),
			zap.Error(err),
		)
		_ = room.RemovePeer(peer.ID())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	answer, err := peer.CreateAnswer()
	if err != nil {
		ws.logger.Error("failed to create answer",
			zap.String("room_id", roomID),
			zap.String("peer_id", peer.ID()),
			zap.Error(err),
		)
		_ = room.RemovePeer(peer.ID())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if err := peer.SetLocalDescription(answer); err != nil {
		ws.logger.Error("failed to set local description",
			zap.String("room_id", roomID),
			zap.String("peer_id", peer.ID()),
			zap.Error(err),
		)
		_ = room.RemovePeer(peer.ID())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	sessionID := uuid.New().String()
	resource := ws.config.WHIPEndpoint + "/" + roomID + "/" + sessionID

	session := &WHIPSession{
		ID:       sessionID,
		RoomID:   roomID,
		PeerID:   peer.ID(),
		Resource: resource,
	}
	ws.sessions[sessionID] = session

	ws.logger.Info("WHIP session created",
		zap.String("room_id", roomID),
		zap.String("peer_id", peer.ID()),
		zap.String("session_id", sessionID),
	)

	c.Header("Content-Type", ContentTypeSDP)
	c.Header("Location", resource)
	c.Header("Access-Control-Expose-Headers", "Location")
	c.Status(http.StatusCreated)
	c.Writer.WriteString(answer.SDP)
}

func (ws *WHIPServer) HandleICECandidate(c *gin.Context) {
	roomID := c.Param("roomId")
	sessionID := c.Param("sessionId")

	if roomID == "" || sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "roomId and sessionId are required"})
		return
	}

	session, ok := ws.sessions[sessionID]
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "session not found"})
		return
	}

	if session.RoomID != roomID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "room mismatch"})
		return
	}

	c.Status(http.StatusNoContent)
}

func (ws *WHIPServer) HandleTeardown(c *gin.Context) {
	roomID := c.Param("roomId")
	sessionID := c.Param("sessionId")

	if roomID == "" || sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "roomId and sessionId are required"})
		return
	}

	session, ok := ws.sessions[sessionID]
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "session not found"})
		return
	}

	if session.RoomID != roomID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "room mismatch"})
		return
	}

	room, ok := ws.roomMgr.GetRoom(roomID)
	if ok {
		_ = room.RemovePeer(session.PeerID)
	}

	delete(ws.sessions, sessionID)

	ws.logger.Info("WHIP session torn down",
		zap.String("room_id", roomID),
		zap.String("session_id", sessionID),
		zap.String("peer_id", session.PeerID),
	)

	c.Status(http.StatusNoContent)
}

func (ws *WHIPServer) GetSession(sessionID string) (*WHIPSession, bool) {
	session, ok := ws.sessions[sessionID]
	return session, ok
}

func (ws *WHIPServer) RemoveSession(sessionID string) {
	delete(ws.sessions, sessionID)
}

func (ws *WHIPServer) SessionCount() int {
	return len(ws.sessions)
}
