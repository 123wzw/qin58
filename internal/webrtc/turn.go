package webrtc

import (
	"fmt"
	"net"

	"github.com/pion/turn/v2"
	"go.uber.org/zap"
)

type TURNServer struct {
	config *TurnConfig
	logger *zap.Logger
	server *turn.Server
}

type TURNUser struct {
	Username string
	Password string
}

func NewTURNServer(config *TurnConfig, logger *zap.Logger) *TURNServer {
	return &TURNServer{
		config: config,
		logger: logger,
	}
}

func (ts *TURNServer) Start() error {
	if !ts.config.Enabled {
		ts.logger.Info("TURN server is disabled")
		return nil
	}

	users := []TURNUser{
		{
			Username: ts.config.Username,
			Password: ts.config.Password,
		},
	}

	udpListener, err := net.ListenPacket("udp4", fmt.Sprintf("0.0.0.0:%d", ts.config.Port))
	if err != nil {
		return fmt.Errorf("failed to create UDP listener: %w", err)
	}

	tcpListener, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", ts.config.TCPPort))
	if err != nil {
		udpListener.Close()
		return fmt.Errorf("failed to create TCP listener: %w", err)
	}

	server, err := turn.NewServer(turn.ServerConfig{
		Realm: ts.config.Realm,
		AuthHandler: func(username string, realm string, srcAddr net.Addr) ([]byte, bool) {
			for _, u := range users {
				if u.Username == username {
					key := turn.GenerateAuthKey(username, realm, u.Password)
					return key, true
				}
			}
			return nil, false
		},
		PacketConnConfigs: []turn.PacketConnConfig{
			{
				PacketConn: udpListener,
				RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{
					RelayAddress: net.ParseIP(ts.config.Host),
					Address:      "0.0.0.0",
				},
			},
		},
		ListenerConfigs: []turn.ListenerConfig{
			{
				Listener: tcpListener,
				RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{
					RelayAddress: net.ParseIP(ts.config.Host),
					Address:      "0.0.0.0",
				},
			},
		},
	})
	if err != nil {
		udpListener.Close()
		tcpListener.Close()
		return fmt.Errorf("failed to create TURN server: %w", err)
	}

	ts.server = server

	ts.logger.Info("TURN server started",
		zap.Int("udp_port", ts.config.Port),
		zap.Int("tcp_port", ts.config.TCPPort),
		zap.String("realm", ts.config.Realm),
	)

	return nil
}

func (ts *TURNServer) Stop() error {
	if ts.server != nil {
		err := ts.server.Close()
		ts.server = nil
		ts.logger.Info("TURN server stopped")
		return err
	}
	return nil
}

func BuildTURNICEServers(config *TurnConfig) []ICEServer {
	if !config.Enabled {
		return nil
	}

	servers := []ICEServer{
		{
			URLs: []string{
				fmt.Sprintf("turn:%s:%d?transport=udp", config.Host, config.Port),
				fmt.Sprintf("turn:%s:%d?transport=tcp", config.Host, config.TCPPort),
			},
			Username:   config.Username,
			Credential: config.Password,
		},
		{
			URLs: []string{
				fmt.Sprintf("turn:%s:%d", config.Host, config.Port),
			},
			Username:   config.Username,
			Credential: config.Password,
		},
	}

	return servers
}
