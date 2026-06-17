package webrtc

import (
	"errors"
	"time"
)

type Config struct {
	ICEServers     []ICEServer `yaml:"ice_servers"`
	TurnServer     TurnConfig  `yaml:"turn_server"`
	MaxPacketSize  int         `yaml:"max_packet_size"`
	WHIPEndpoint   string      `yaml:"whip_endpoint"`
	MaxRoomSize    int         `yaml:"max_room_size"`
	IdleTimeout    time.Duration `yaml:"idle_timeout"`
}

type ICEServer struct {
	URLs       []string `yaml:"urls"`
	Username   string   `yaml:"username,omitempty"`
	Credential string   `yaml:"credential,omitempty"`
}

type TurnConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Realm    string `yaml:"realm"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	TCPPort  int    `yaml:"tcp_port"`
}

func (c *Config) Validate() error {
	if c.MaxPacketSize <= 0 {
		c.MaxPacketSize = 65536
	}
	if c.MaxRoomSize <= 0 {
		c.MaxRoomSize = 10
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 300 * time.Second
	}
	if c.WHIPEndpoint == "" {
		c.WHIPEndpoint = "/api/whip"
	}
	if len(c.ICEServers) == 0 {
		return errors.New("at least one ICE server is required")
	}
	return nil
}
