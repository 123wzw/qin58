package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	abr "live-platform/internal/abr"
	"live-platform/internal/ai"
	"live-platform/internal/api/rooms"
	"live-platform/internal/api/stats"
	"live-platform/internal/config"
	"live-platform/internal/db"
	"live-platform/internal/logger"
	"live-platform/internal/middleware"
	"live-platform/internal/models"
	"live-platform/internal/recording"
	"live-platform/internal/streaming/dash"
	"live-platform/internal/streaming/flv"
	"live-platform/internal/streaming/hls"
	transcode "live-platform/internal/transcode"
	webrtc "live-platform/internal/webrtc"
)

type Server struct {
	config       *config.Config
	engine       *gin.Engine
	server       *http.Server
	db           *pgxpool.Pool

	webrtcServer   *webrtc.WebRTCServer
	transcodeSvc   *transcode.TranscodeService
	hlsServer      *hls.HLSServer
	dashServer     *dash.DASHServer
	flvServer      *flv.FLVServer
	abrController  *abr.ABRController
	recordingSvc   *recording.RecordingService
	aiSvc          *ai.AIService

	roomHandler    *rooms.RoomHandler
	statsHandler   *stats.StatsHandler
	abrHandler     *abr.APIHandler
	recordingHdlr  *recording.APIHandler
	aiHandler      *ai.Handler
}

func NewServer(cfg *config.Config) (*Server, error) {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()

	s := &Server{
		config: cfg,
		engine: engine,
		db:     db.GetPool(),
	}

	if err := s.initServices(); err != nil {
		return nil, fmt.Errorf("init services failed: %w", err)
	}

	s.setupMiddleware()
	s.setupRoutes()

	return s, nil
}

func (s *Server) initServices() error {
	webrtcConfig := webrtc.LoadConfigFromYAML(struct {
		ICEServers []struct {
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
		WHIPEndpoint  string `yaml:"whip_endpoint"`
		MaxRoomSize   int `yaml:"max_room_size"`
		IdleTimeout   int `yaml:"idle_timeout"`
	}{
		MaxPacketSize: s.config.WebRTC.MaxPacketSize,
		WHIPEndpoint:  s.config.WebRTC.WHIPEndpoint,
		MaxRoomSize:   s.config.WebRTC.MaxRoomSize,
		IdleTimeout:   s.config.WebRTC.IdleTimeout,
	})

	for _, srv := range s.config.WebRTC.ICEServers {
		webrtcConfig.ICEServers = append(webrtcConfig.ICEServers, webrtc.ICEServer{
			URLs:       srv.URLs,
			Username:   srv.Username,
			Credential: srv.Credential,
		})
	}

	webrtcConfig.TurnServer = webrtc.TurnConfig{
		Enabled:  s.config.WebRTC.TurnServer.Enabled,
		Host:     s.config.WebRTC.TurnServer.Host,
		Port:     s.config.WebRTC.TurnServer.Port,
		Realm:    s.config.WebRTC.TurnServer.Realm,
		Username: s.config.WebRTC.TurnServer.Username,
		Password: s.config.WebRTC.TurnServer.Password,
		TCPPort:  s.config.WebRTC.TurnServer.TCPPort,
	}

	var err error
	s.webrtcServer, err = webrtc.NewWebRTCServer(webrtcConfig, logger.L())
	if err != nil {
		return fmt.Errorf("create webrtc server failed: %w", err)
	}

	transcodeConfig := &transcode.Config{
		FFmpegPath:  s.config.Transcode.FFmpegPath,
		FFprobePath: s.config.Transcode.FFprobePath,
		TempDir:     s.config.Storage.TempDir,
		HLS: transcode.HLSConfig{
			Enabled:         s.config.HLS.Enabled,
			SegmentDuration: s.config.HLS.SegmentDuration,
			PlaylistSize:    s.config.HLS.PlaylistSize,
			LLHLS: transcode.LLHLSConfig{
				Enabled:      s.config.HLS.LLHLS.Enabled,
				PartDuration: s.config.HLS.LLHLS.PartDuration,
				PreloadHint:  s.config.HLS.LLHLS.PreloadHint,
			},
			OutputDir: s.config.HLS.OutputDir,
		},
		DASH: transcode.DASHConfig{
			Enabled:         s.config.DASH.Enabled,
			SegmentDuration: s.config.DASH.SegmentDuration,
			MinBufferTime:   s.config.DASH.MinBufferTime,
			OutputDir:       s.config.DASH.OutputDir,
		},
		Recording: transcode.RecordingConfig{
			Enabled:         s.config.Recording.Enabled,
			OutputDir:       s.config.Recording.OutputDir,
			AutoDeleteLocal: s.config.Recording.AutoDeleteLocal,
			RetentionDays:   s.config.Recording.RetentionDays,
		},
	}

	for _, p := range s.config.Transcode.Profiles {
		transcodeConfig.Profiles = append(transcodeConfig.Profiles, transcode.Profile{
			Name:         p.Name,
			Width:        p.Width,
			Height:       p.Height,
			VideoBitrate: p.VideoBitrate,
			AudioBitrate: p.AudioBitrate,
			FPS:          p.FPS,
			Preset:       p.Preset,
		})
	}

	s.transcodeSvc = transcode.NewTranscodeService(transcodeConfig)

	hlsConfig := hls.NewConfigFromGlobal(&struct {
		Enabled         bool
		SegmentDuration float64
		PlaylistSize    int
		LLHLS           struct {
			Enabled      bool
			PartDuration float64
			PreloadHint  bool
		}
		OutputDir string
	}{
		Enabled:         s.config.HLS.Enabled,
		SegmentDuration: s.config.HLS.SegmentDuration,
		PlaylistSize:    s.config.HLS.PlaylistSize,
		OutputDir:       s.config.HLS.OutputDir,
	})
	hlsConfig.LLHLS.Enabled = s.config.HLS.LLHLS.Enabled
	hlsConfig.LLHLS.PartDuration = s.config.HLS.LLHLS.PartDuration
	hlsConfig.LLHLS.PreloadHint = s.config.HLS.LLHLS.PreloadHint

	s.hlsServer = hls.NewServer(hlsConfig, logger.L())

	s.dashServer = dash.NewDASHServer(&dash.Config{
		Enabled:         s.config.DASH.Enabled,
		SegmentDuration: s.config.DASH.SegmentDuration,
		MinBufferTime:   s.config.DASH.MinBufferTime,
		OutputDir:       s.config.DASH.OutputDir,
	}, logger.L())

	s.flvServer = flv.NewFLVServer(&flv.Config{
		Enabled:      s.config.FLV.Enabled,
		GOPCache:     s.config.FLV.GOPCache,
		MaxClients:   1000,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		HeartbeatInterval: 10 * time.Second,
	}, logger.L())

	s.abrController = abr.NewABRController(&abr.Config{
		BandwidthWindow:    30 * time.Second,
		BufferThreshold:    2.0,
		SwitchCooldown:     10 * time.Second,
		UpgradeThreshold:   0.8,
		DowngradeThreshold: 0.5,
		HysteresisFactor:   0.1,
		MaxSwitchesPerHour: 12,
	}, logger.L())

	s.recordingSvc = recording.NewRecordingService(&recording.Config{
		OutputDir: s.config.Recording.OutputDir,
		MinIO: recording.MinIOConfig{
			Endpoint:  s.config.Recording.MinIO.Endpoint,
			AccessKey: s.config.Recording.MinIO.AccessKey,
			SecretKey: s.config.Recording.MinIO.SecretKey,
			Bucket:    s.config.Recording.MinIO.Bucket,
			UseSSL:    s.config.Recording.MinIO.UseSSL,
		},
		AutoDeleteLocal: s.config.Recording.AutoDeleteLocal,
		RetentionDays:   s.config.Recording.RetentionDays,
		ChunkSize:       64 * 1024 * 1024,
		MaxRetries:      3,
	}, logger.L())

	roomRepo := rooms.NewRoomRepository()
	roomService := rooms.NewRoomService(roomRepo)
	s.roomHandler = rooms.NewRoomHandler(roomService, roomRepo)

	statsRepo := stats.NewStatsRepository()
	statsService := stats.NewStatsService(statsRepo, roomRepo)
	s.statsHandler = stats.NewStatsHandler(statsService)

	s.abrHandler = abr.NewAPIHandler(s.abrController)
	s.recordingHdlr = recording.NewAPIHandler(s.recordingSvc)

	transcodeForwarder := webrtc.NewTranscodeForwarder(s.transcodeSvc)
	s.webrtcServer.RegisterForwarder("transcode", transcodeForwarder)

	s.webrtcServer.SetOnPublisherReconnected(func(roomID string) {
		streamKey := roomID

		logger.L().Info("Publisher reconnected, resetting downstream services",
			zap.String("room_id", roomID),
			zap.String("stream_key", streamKey),
		)

		if err := s.transcodeSvc.ResetSession(streamKey); err != nil {
			logger.L().Error("Failed to reset transcode session on reconnect",
				zap.String("room_id", roomID),
				zap.Error(err),
			)
		}

		if stream, exists := s.hlsServer.GetStream(streamKey); exists {
			stream.Reset()
			logger.L().Info("HLS stream reset on reconnect",
				zap.String("stream_key", streamKey),
			)
		}

		if s.flvServer != nil {
			if err := s.flvServer.ResetStream(streamKey); err != nil {
				logger.L().Error("Failed to reset FLV stream on reconnect",
					zap.String("room_id", roomID),
					zap.Error(err),
				)
			}
		}
	})

	s.aiSvc, err = ai.NewAIService(&s.config.AI, s.db, s.recordingSvc.GetMinIOClient())
	if err != nil {
		logger.Warn("创建AI服务失败，AI功能将不可用",
			zap.Error(err),
		)
	} else {
		ctx := context.Background()
		if err := s.aiSvc.Start(ctx); err != nil {
			logger.Warn("启动AI服务失败，AI功能将不可用",
				zap.Error(err),
			)
			s.aiSvc = nil
		} else {
			s.aiHandler = ai.NewHandler(s.aiSvc)
		}
	}

	s.recordingSvc.SetOnRecordingUploaded(func(recording *models.Recording) {
		if s.config.AI.Enabled && s.config.AI.AutoProcessOnRecordingEnd && s.aiSvc != nil {
			logger.Info("录制上传完成，触发AI处理",
				zap.String("recording_id", recording.RecordingID),
			)
			s.aiSvc.OnRecordingComplete(recording.RecordingID)
		}
	})

	return nil
}

func (s *Server) setupMiddleware() {
	s.engine.Use(gin.Recovery())
	s.engine.Use(middleware.RequestIDMiddleware())
	s.engine.Use(middleware.RealIPMiddleware())
	s.engine.Use(loggerMiddleware())
	s.engine.Use(corsMiddleware())
	s.engine.Use(middleware.RateLimitMiddleware(100, time.Minute))
}

func (s *Server) setupRoutes() {
	s.engine.GET("/health", s.healthHandler)

	s.engine.Static("/pusher", "./web/pusher")
	s.engine.Static("/player", "./web/player")
	s.engine.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"message": "Live Platform API",
			"version": "1.0.0",
			"docs": gin.H{
				"pusher":  "/pusher/pusher.html",
				"player":  "/player/player.html",
				"api_v1":  "/api/v1/",
			},
		})
	})

	v1 := s.engine.Group("/api/v1")
	{
		v1.GET("/", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"message": "Live Platform API v1",
				"version": "1.0.0",
			})
		})

		authMiddleware := middleware.AuthMiddleware()

		s.roomHandler.RegisterRoutes(v1, authMiddleware)
		s.statsHandler.RegisterRoutes(v1, authMiddleware)
		s.abrHandler.RegisterRoutes(v1)
		s.recordingHdlr.RegisterRoutes(v1, authMiddleware)

		if s.aiHandler != nil {
			s.aiHandler.RegisterRoutes(v1)
		}
	}

	api := s.engine.Group("/api")
	{
		s.webrtcServer.RegisterRoutes(api)
	}

	stream := s.engine.Group("/stream")
	{
		hlsHandler := hls.NewHandler(s.hlsServer, logger.L())
		hlsHandler.RegisterGinRoutes(stream)

		dashHandler := dash.NewHandler(s.dashServer)
		dashHandler.RegisterRoutes(stream)

		flvHandler := flv.NewHandler(s.flvServer)
		flvHandler.RegisterRoutes(stream)
	}

	s.engine.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "not found",
			"path":  c.Request.URL.Path,
		})
	})
}

func (s *Server) Start() error {
	if err := s.webrtcServer.Start(); err != nil {
		logger.Error("启动WebRTC服务器失败", zap.Error(err))
		return err
	}
	logger.Info("WebRTC服务器启动成功")

	s.transcodeSvc.Start()
	logger.Info("转码服务启动成功")

	if err := s.hlsServer.Start(); err != nil {
		logger.Error("启动HLS服务器失败", zap.Error(err))
	}
	logger.Info("HLS服务器启动成功")

	if err := s.dashServer.Start(); err != nil {
		logger.Error("启动DASH服务器失败", zap.Error(err))
	}
	logger.Info("DASH服务器启动成功")

	if err := s.flvServer.Start(); err != nil {
		logger.Error("启动FLV服务器失败", zap.Error(err))
	}
	logger.Info("FLV服务器启动成功")

	if err := s.recordingSvc.Start(); err != nil {
		logger.Error("启动录制服务失败", zap.Error(err))
	}
	logger.Info("录制服务启动成功")

	addr := fmt.Sprintf("%s:%d", s.config.Server.Host, s.config.Server.HTTPPort)
	s.server = &http.Server{
		Addr:    addr,
		Handler: s.engine,
	}

	logger.Info("HTTP服务器启动中", zap.String("addr", addr))

	go func() {
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("HTTP服务器启动失败", zap.Error(err))
		}
	}()

	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	logger.Info("开始优雅关机...")

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	logger.Info("停止WebRTC服务器...")
	if err := s.webrtcServer.Stop(); err != nil {
		logger.Error("停止WebRTC服务器失败", zap.Error(err))
	}

	logger.Info("停止转码服务...")
	s.transcodeSvc.Stop()

	logger.Info("停止HLS服务器...")
	if err := s.hlsServer.Stop(); err != nil {
		logger.Error("停止HLS服务器失败", zap.Error(err))
	}

	logger.Info("停止DASH服务器...")
	if err := s.dashServer.Stop(); err != nil {
		logger.Error("停止DASH服务器失败", zap.Error(err))
	}

	logger.Info("停止FLV服务器...")
	if err := s.flvServer.Stop(); err != nil {
		logger.Error("停止FLV服务器失败", zap.Error(err))
	}

	logger.Info("停止录制服务...")
	if err := s.recordingSvc.Stop(); err != nil {
		logger.Error("停止录制服务失败", zap.Error(err))
	}

	if s.aiSvc != nil {
		logger.Info("停止AI服务...")
		s.aiSvc.Stop()
	}

	logger.Info("停止HTTP服务器...")
	if err := s.server.Shutdown(ctx); err != nil {
		logger.Error("停止HTTP服务器失败", zap.Error(err))
		return err
	}

	logger.Info("所有服务已停止")
	return nil
}

func (s *Server) healthHandler(c *gin.Context) {
	services := gin.H{
		"webrtc":    "running",
		"transcode": "running",
		"hls":       "running",
		"dash":      "running",
		"flv":       "running",
		"recording": "running",
	}

	if s.aiSvc != nil {
		services["ai"] = "running"
	} else if s.config.AI.Enabled {
		services["ai"] = "failed"
	} else {
		services["ai"] = "disabled"
	}

	c.JSON(http.StatusOK, gin.H{
		"status":   "ok",
		"time":     time.Now().Unix(),
		"services": services,
	})
}

func loggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		method := c.Request.Method

		c.Next()

		latency := time.Since(start)
		statusCode := c.Writer.Status()
		clientIP := c.ClientIP()
		requestID, _ := c.Get("request_id")

		logger.Info("HTTP请求",
			zap.String("method", method),
			zap.String("path", path),
			zap.Int("status", statusCode),
			zap.Duration("latency", latency),
			zap.String("client_ip", clientIP),
			zap.String("request_id", fmt.Sprintf("%v", requestID)),
		)
	}
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, X-Requested-With")
		c.Writer.Header().Set("Access-Control-Expose-Headers", "Location, X-Request-ID")
		c.Writer.Header().Set("Access-Control-Max-Age", "86400")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

func (s *Server) Engine() *gin.Engine {
	return s.engine
}

func (s *Server) WebRTCServer() *webrtc.WebRTCServer {
	return s.webrtcServer
}

func (s *Server) TranscodeService() *transcode.TranscodeService {
	return s.transcodeSvc
}

func (s *Server) HLSServer() *hls.HLSServer {
	return s.hlsServer
}

func (s *Server) DASHServer() *dash.DASHServer {
	return s.dashServer
}

func (s *Server) FLVServer() *flv.FLVServer {
	return s.flvServer
}

func (s *Server) RecordingService() *recording.RecordingService {
	return s.recordingSvc
}

func (s *Server) ABRController() *abr.ABRController {
	return s.abrController
}
