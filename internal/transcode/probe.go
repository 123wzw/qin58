package transcode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"time"
)

type StreamInfo struct {
	Format  *FormatInfo   `json:"format"`
	Streams []Stream      `json:"streams"`
}

type FormatInfo struct {
	Filename       string `json:"filename"`
	NbStreams      int    `json:"nb_streams"`
	FormatName     string `json:"format_name"`
	FormatLongName string `json:"format_long_name"`
	Duration       string `json:"duration"`
	Size           string `json:"size"`
	BitRate        string `json:"bit_rate"`
}

type Stream struct {
	Index          int    `json:"index"`
	CodecType      string `json:"codec_type"`
	CodecName      string `json:"codec_name"`
	CodecLongName  string `json:"codec_long_name"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	PixFmt         string `json:"pix_fmt"`
	RFrameRate     string `json:"r_frame_rate"`
	AvgFrameRate   string `json:"avg_frame_rate"`
	SampleRate     string `json:"sample_rate"`
	Channels       int    `json:"channels"`
	ChannelLayout  string `json:"channel_layout"`
	BitRate        string `json:"bit_rate"`
	TimeBase       string `json:"time_base"`
}

type ProbeResult struct {
	HasVideo     bool
	HasAudio     bool
	VideoCodec   string
	AudioCodec   string
	Width        int
	Height       int
	FPS          float64
	Duration     time.Duration
	VideoBitrate int64
	AudioBitrate int64
}

type Prober struct {
	ffprobePath string
}

func NewProber(ffprobePath string) *Prober {
	return &Prober{
		ffprobePath: ffprobePath,
	}
}

func (p *Prober) ProbeFile(filePath string) (*ProbeResult, error) {
	cmd := exec.Command(p.ffprobePath,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		filePath,
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w, stderr: %s", err, stderr.String())
	}

	var info StreamInfo
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		return nil, fmt.Errorf("parse ffprobe output failed: %w", err)
	}

	return parseProbeResult(&info), nil
}

func (p *Prober) ProbeUDP(port int, timeout time.Duration) (*ProbeResult, error) {
	cmd := exec.Command(p.ffprobePath,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-timeout", strconv.Itoa(int(timeout.Milliseconds())*1000),
		fmt.Sprintf("udp://0.0.0.0:%d", port),
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffprobe udp failed: %w, stderr: %s", err, stderr.String())
	}

	var info StreamInfo
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		return nil, fmt.Errorf("parse ffprobe output failed: %w", err)
	}

	return parseProbeResult(&info), nil
}

func parseProbeResult(info *StreamInfo) *ProbeResult {
	result := &ProbeResult{}

	if info.Format != nil {
		if info.Format.Duration != "" {
			if dur, err := strconv.ParseFloat(info.Format.Duration, 64); err == nil {
				result.Duration = time.Duration(dur * float64(time.Second))
			}
		}
	}

	for _, stream := range info.Streams {
		switch stream.CodecType {
		case "video":
			result.HasVideo = true
			result.VideoCodec = stream.CodecName
			result.Width = stream.Width
			result.Height = stream.Height
			if stream.RFrameRate != "" {
				result.FPS = parseFrameRate(stream.RFrameRate)
			}
			if stream.BitRate != "" {
				if br, err := strconv.ParseInt(stream.BitRate, 10, 64); err == nil {
					result.VideoBitrate = br
				}
			}
		case "audio":
			result.HasAudio = true
			result.AudioCodec = stream.CodecName
			if stream.BitRate != "" {
				if br, err := strconv.ParseInt(stream.BitRate, 10, 64); err == nil {
					result.AudioBitrate = br
				}
			}
		}
	}

	return result
}

func parseFrameRate(rate string) float64 {
	var num, den int
	if _, err := fmt.Sscanf(rate, "%d/%d", &num, &den); err != nil {
		return 0
	}
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}
