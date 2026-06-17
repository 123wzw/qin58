package hls

import (
	"live-platform/internal/config"
	"net/http"

	"go.uber.org/zap"
)

type Server = HLSServer
type StreamConfig = Config

func NewServer(cfg *config.HLSConfig, logger *zap.Logger) *HLSServer {
	hlsCfg := NewConfigFromGlobal(cfg)
	return NewHLSServer(hlsCfg, logger)
}

func NewServerWithConfig(cfg *Config, logger *zap.Logger) *HLSServer {
	return NewHLSServer(cfg, logger)
}

func NewDefaultServer(logger *zap.Logger) *HLSServer {
	cfg := NewDefaultConfig()
	return NewHLSServer(cfg, logger)
}

func NewHTTPHandler(server *HLSServer) http.Handler {
	return NewHandler(server)
}

func NewQuality(name string, width, height int, videoBitrate, audioBitrate string, fps int) Quality {
	return Quality{
		Name:         name,
		Width:        width,
		Height:       height,
		VideoBitrate: videoBitrate,
		AudioBitrate: audioBitrate,
		FPS:          fps,
	}
}

func NewQualityWithBandwidth(name string, width, height int, videoBitrate, audioBitrate string, fps, bandwidth int, codecs string) Quality {
	return Quality{
		Name:         name,
		Width:        width,
		Height:       height,
		VideoBitrate: videoBitrate,
		AudioBitrate: audioBitrate,
		FPS:          fps,
		Bandwidth:    bandwidth,
		Codecs:       codecs,
	}
}

func QualitiesFromTranscodeProfiles(profiles []config.TranscodeProfile) []Quality {
	qualities := make([]Quality, len(profiles))
	for i, p := range profiles {
		qualities[i] = Quality{
			Name:         p.Name,
			Width:        p.Width,
			Height:       p.Height,
			VideoBitrate: p.VideoBitrate,
			AudioBitrate: p.AudioBitrate,
			FPS:          p.FPS,
		}
	}
	return qualities
}
