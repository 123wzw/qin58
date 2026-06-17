package abr

import "time"

// Config ABR配置
type Config struct {
	MinBandwidthSamples int           `yaml:"min_bandwidth_samples"`
	MaxBandwidthSamples int           `yaml:"max_bandwidth_samples"`
	BandwidthWindow     time.Duration `yaml:"bandwidth_window"`
	MinBufferLevel      float64       `yaml:"min_buffer_level"`
	OptimalBufferLevel  float64       `yaml:"optimal_buffer_level"`
	MaxBufferLevel      float64       `yaml:"max_buffer_level"`
	SwitchCooldown      time.Duration `yaml:"switch_cooldown"`
	UpSwitchThreshold   float64       `yaml:"up_switch_threshold"`
	DownSwitchThreshold float64       `yaml:"down_switch_threshold"`
	HysteresisFactor    float64       `yaml:"hysteresis_factor"`
	MaxSwitchPerHour    int           `yaml:"max_switch_per_hour"`
	EnableABR           bool          `yaml:"enable_abr"`
}

// DefaultConfig 默认ABR配置
func DefaultConfig() *Config {
	return &Config{
		MinBandwidthSamples: 5,
		MaxBandwidthSamples: 30,
		BandwidthWindow:     30 * time.Second,
		MinBufferLevel:      2.0,
		OptimalBufferLevel:  8.0,
		MaxBufferLevel:      30.0,
		SwitchCooldown:      10 * time.Second,
		UpSwitchThreshold:   1.2,
		DownSwitchThreshold: 0.8,
		HysteresisFactor:    1.1,
		MaxSwitchPerHour:    12,
		EnableABR:           true,
	}
}
