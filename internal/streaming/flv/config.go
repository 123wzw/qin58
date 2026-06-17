package flv

type Config struct {
	Enabled        bool
	GOPCache       bool
	MaxGOPCache    int
	MaxClients     int
	WriteTimeout   int
	ReadTimeout    int
	HeartbeatInterval int
	ChunkSize      int
}

func NewDefaultConfig() *Config {
	return &Config{
		Enabled:         true,
		GOPCache:        true,
		MaxGOPCache:     3,
		MaxClients:      1000,
		WriteTimeout:    10,
		ReadTimeout:     30,
		HeartbeatInterval: 30,
		ChunkSize:       4096,
	}
}
