package hls

import (
	"live-platform/internal/config"
)

type Config struct {
	SegmentDuration float64
	PlaylistSize    int
	LLHLS           LLHLSConfig
	OutputDir       string
}

type LLHLSConfig struct {
	Enabled      bool
	PartDuration float64
	PreloadHint  bool
}

func NewConfigFromGlobal(cfg *config.HLSConfig) *Config {
	return &Config{
		SegmentDuration: cfg.SegmentDuration,
		PlaylistSize:    cfg.PlaylistSize,
		LLHLS: LLHLSConfig{
			Enabled:      cfg.LLHLS.Enabled,
			PartDuration: cfg.LLHLS.PartDuration,
			PreloadHint:  cfg.LLHLS.PreloadHint,
		},
		OutputDir: cfg.OutputDir,
	}
}

func NewDefaultConfig() *Config {
	return &Config{
		SegmentDuration: 2.0,
		PlaylistSize:    6,
		LLHLS: LLHLSConfig{
			Enabled:      true,
			PartDuration: 0.2,
			PreloadHint:  true,
		},
		OutputDir: "./data/hls",
	}
}
