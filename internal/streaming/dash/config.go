package dash

type Config struct {
	Enabled         bool
	SegmentDuration float64
	MinBufferTime   float64
	OutputDir       string
	CacheTTL        int
	MaxAgeManifest  int
	MaxAgeSegment   int
}

func NewDefaultConfig() *Config {
	return &Config{
		Enabled:         true,
		SegmentDuration: 2.0,
		MinBufferTime:   2.0,
		OutputDir:       "./data/dash",
		CacheTTL:        3600,
		MaxAgeManifest:  1,
		MaxAgeSegment:   604800,
	}
}
