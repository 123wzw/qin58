package webrtc

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pion/webrtc/v3"
	"go.uber.org/zap"
)

type WebRTCServer struct {
	config        *Config
	logger        *zap.Logger
	webrtcAPI     *webrtc.API
	roomMgr       *RoomManager
	whipServer    *WHIPServer
	turnServer    *TURNServer
	forwarderMgr  *ForwarderManager
	cleanupTicker *time.Ticker
}

func NewWebRTCServer(config *Config, logger *zap.Logger) (*WebRTCServer, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	api, err := NewWebRTCAPI(config)
	if err != nil {
		return nil, err
	}

	forwarderMgr := NewForwarderManager()

	roomMgr := NewRoomManager(config, api, forwarderMgr, logger)

	whipServer := NewWHIPServer(roomMgr, config, logger)

	turnServer := NewTURNServer(&config.TurnServer, logger)

	srv := &WebRTCServer{
		config:       config,
		logger:       logger,
		webrtcAPI:    api,
		roomMgr:      roomMgr,
		whipServer:   whipServer,
		turnServer:   turnServer,
		forwarderMgr: forwarderMgr,
	}

	return srv, nil
}

func (s *WebRTCServer) Start() error {
	if err := s.turnServer.Start(); err != nil {
		s.logger.Error("failed to start TURN server", zap.Error(err))
		return err
	}

	s.cleanupTicker = s.roomMgr.StartCleanupTicker()

	s.logger.Info("WebRTC server started",
		zap.Int("max_room_size", s.config.MaxRoomSize),
		zap.Duration("idle_timeout", s.config.IdleTimeout),
	)

	return nil
}

func (s *WebRTCServer) Stop() error {
	if s.cleanupTicker != nil {
		s.cleanupTicker.Stop()
		s.cleanupTicker = nil
	}

	if err := s.turnServer.Stop(); err != nil {
		s.logger.Error("failed to stop TURN server", zap.Error(err))
	}

	roomIDs := s.roomMgr.ListRooms()
	for _, id := range roomIDs {
		s.roomMgr.RemoveRoom(id)
	}

	s.logger.Info("WebRTC server stopped")
	return nil
}

func (s *WebRTCServer) RegisterRoutes(router *gin.RouterGroup) {
	s.whipServer.RegisterRoutes(router)
}

func (s *WebRTCServer) RoomManager() *RoomManager {
	return s.roomMgr
}

func (s *WebRTCServer) WHIPServer() *WHIPServer {
	return s.whipServer
}

func (s *WebRTCServer) ForwarderManager() *ForwarderManager {
	return s.forwarderMgr
}

func (s *WebRTCServer) Config() *Config {
	return s.config
}

func (s *WebRTCServer) RegisterForwarder(name string, forwarder RTPForwarder) {
	s.forwarderMgr.Register(name, forwarder)
}

func (s *WebRTCServer) UnregisterForwarder(name string) {
	s.forwarderMgr.Unregister(name)
}

func (s *WebRTCServer) SetOnPublisherReconnected(fn func(roomID string)) {
	s.roomMgr.SetOnPublisherReconnected(fn)
	s.logger.Info("WebRTC server publisher reconnect callback registered")
}

func LoadConfigFromYAML(webrtcCfg struct {
	ICEServers    []struct {
		URLs       []string `yaml:"urls"`
		Username   string   `yaml:"username"`
		Credential string   `yaml:"credential"`
	} `yaml:"ice_servers"`
	TurnServer struct {
		Enabled  bool   `yaml:"enabled"`
		Host     string `yaml:"host"`
		Port     int    `yaml:"port"`
		Realm    string `yaml:"realm"`
		Username string `yaml:"username"`
		Password string `yaml:"password"`
		TCPPort  int    `yaml:"tcp_port"`
	} `yaml:"turn_server"`
	MaxPacketSize int `yaml:"max_packet_size"`
}) *Config {
	config := &Config{
		MaxPacketSize: webrtcCfg.MaxPacketSize,
		TurnServer: TurnConfig{
			Enabled:  webrtcCfg.TurnServer.Enabled,
			Host:     webrtcCfg.TurnServer.Host,
			Port:     webrtcCfg.TurnServer.Port,
			Realm:    webrtcCfg.TurnServer.Realm,
			Username: webrtcCfg.TurnServer.Username,
			Password: webrtcCfg.TurnServer.Password,
			TCPPort:  webrtcCfg.TurnServer.TCPPort,
		},
	}

	for _, s := range webrtcCfg.ICEServers {
		config.ICEServers = append(config.ICEServers, ICEServer{
			URLs:       s.URLs,
			Username:   s.Username,
			Credential: s.Credential,
		})
	}

	if config.TurnServer.Enabled {
		turnServers := BuildTURNICEServers(&config.TurnServer)
		config.ICEServers = append(config.ICEServers, turnServers...)
	}

	return config
}
