package transcode

type Profile struct {
	Name          string `yaml:"name"`
	Width         int    `yaml:"width"`
	Height        int    `yaml:"height"`
	VideoBitrate  string `yaml:"video_bitrate"`
	AudioBitrate  string `yaml:"audio_bitrate"`
	FPS           int    `yaml:"fps"`
	Preset        string `yaml:"preset"`
}

type HLSConfig struct {
	Enabled         bool    `yaml:"enabled"`
	SegmentDuration float64 `yaml:"segment_duration"`
	PlaylistSize    int     `yaml:"playlist_size"`
	LLHLS           LLHLSConfig `yaml:"ll_hls"`
	OutputDir       string  `yaml:"output_dir"`
}

type LLHLSConfig struct {
	Enabled      bool    `yaml:"enabled"`
	PartDuration float64 `yaml:"part_duration"`
	PreloadHint  bool    `yaml:"preload_hint"`
}

type DASHConfig struct {
	Enabled         bool    `yaml:"enabled"`
	SegmentDuration float64 `yaml:"segment_duration"`
	MinBufferTime   float64 `yaml:"min_buffer_time"`
	OutputDir       string  `yaml:"output_dir"`
}

type RecordingConfig struct {
	Enabled         bool   `yaml:"enabled"`
	OutputDir       string `yaml:"output_dir"`
	AutoDeleteLocal bool   `yaml:"auto_delete_local"`
	RetentionDays   int    `yaml:"retention_days"`
}

type Config struct {
	FFmpegPath  string           `yaml:"ffmpeg_path"`
	FFprobePath string           `yaml:"ffprobe_path"`
	Profiles    []Profile        `yaml:"profiles"`
	HLS         HLSConfig        `yaml:"hls"`
	DASH        DASHConfig       `yaml:"dash"`
	Recording   RecordingConfig  `yaml:"recording"`
	TempDir     string           `yaml:"temp_dir"`
}

type InputSource struct {
	Type      string
	UDPPort   int
	StreamKey string
}

func NewDefaultConfig() *Config {
	return &Config{
		FFmpegPath:  "ffmpeg",
		FFprobePath: "ffprobe",
		Profiles: []Profile{
			{
				Name:         "1080p",
				Width:        1920,
				Height:       1080,
				VideoBitrate: "4000k",
				AudioBitrate: "128k",
				FPS:          30,
				Preset:       "fast",
			},
			{
				Name:         "720p",
				Width:        1280,
				Height:       720,
				VideoBitrate: "2000k",
				AudioBitrate: "96k",
				FPS:          30,
				Preset:       "fast",
			},
			{
				Name:         "480p",
				Width:        854,
				Height:       480,
				VideoBitrate: "800k",
				AudioBitrate: "64k",
				FPS:          25,
				Preset:       "fast",
			},
		},
		HLS: HLSConfig{
			Enabled:         true,
			SegmentDuration: 2.0,
			PlaylistSize:    6,
			LLHLS: LLHLSConfig{
				Enabled:      true,
				PartDuration: 0.2,
				PreloadHint:  true,
			},
			OutputDir: "./data/hls",
		},
		DASH: DASHConfig{
			Enabled:         true,
			SegmentDuration: 2.0,
			MinBufferTime:   2.0,
			OutputDir:       "./data/dash",
		},
		Recording: RecordingConfig{
			Enabled:         true,
			OutputDir:       "./data/recordings",
			AutoDeleteLocal: true,
			RetentionDays:   30,
		},
		TempDir: "./data/tmp",
	}
}
