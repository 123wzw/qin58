package transcode

import (
	"fmt"
	"path/filepath"
	"strconv"
)

type HLSEncoder struct {
	config *HLSConfig
}

func NewHLSEncoder(config *HLSConfig) *HLSEncoder {
	return &HLSEncoder{
		config: config,
	}
}

func (h *HLSEncoder) BuildArgs(streamKey string, profiles []Profile) []string {
	if !h.config.Enabled {
		return nil
	}

	var args []string

	streamDir := filepath.Join(h.config.OutputDir, streamKey)

	args = append(args, "-var_stream_map", h.buildVarStreamMap(profiles))

	if h.config.LLHLS.Enabled {
		args = append(args, h.buildLLHLSArgs()...)
	}

	args = append(args,
		"-f", "hls",
		"-hls_time", fmt.Sprintf("%.3f", h.config.SegmentDuration),
		"-hls_list_size", strconv.Itoa(h.config.PlaylistSize),
		"-hls_flags", "independent_segments+delete_segments",
		"-hls_segment_type", "mpegts",
		"-master_pl_name", "master.m3u8",
		"-hls_segment_filename", filepath.Join(streamDir, "v%v", "segment_%03d.ts"),
		filepath.Join(streamDir, "v%v", "index.m3u8"),
	)

	return args
}

func (h *HLSEncoder) buildVarStreamMap(profiles []Profile) string {
	var streamMap string
	for i, profile := range profiles {
		if i > 0 {
			streamMap += " "
		}
		streamMap += fmt.Sprintf("v:%d,a:%d,name:%s", i, i, profile.Name)
	}
	return streamMap
}

func (h *HLSEncoder) buildLLHLSArgs() []string {
	args := []string{
		"-hls_playlist_type", "event",
		"-hls_fmp4_init_filename", "init.mp4",
	}

	if h.config.LLHLS.PartDuration > 0 {
		args = append(args,
			"-hls_time", fmt.Sprintf("%.3f", h.config.SegmentDuration),
			"-hls_fmp4_init_filename", "init.mp4",
		)
	}

	if h.config.LLHLS.PreloadHint {
		args = append(args, "-hls_playlist_type", "event")
	}

	return args
}

func (h *HLSEncoder) GetMasterPlaylistPath(streamKey string) string {
	return filepath.Join(h.config.OutputDir, streamKey, "master.m3u8")
}

func (h *HLSEncoder) GetVariantPlaylistPath(streamKey string, variant string) string {
	return filepath.Join(h.config.OutputDir, streamKey, variant, "index.m3u8")
}

func (h *HLSEncoder) GetStreamDir(streamKey string) string {
	return filepath.Join(h.config.OutputDir, streamKey)
}

func BuildVideoEncodeArgs(profiles []Profile) []string {
	var args []string

	filterComplex := ""
	for i, profile := range profiles {
		if i > 0 {
			filterComplex += "; "
		}
		filterComplex += fmt.Sprintf("[0:v]split=%d[v%dout]", len(profiles), i)
	}

	for i, profile := range profiles {
		if i > 0 {
			filterComplex += "; "
		}
		filterComplex += fmt.Sprintf("[v%dout]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d[v%d]",
			i, profile.Width, profile.Height, profile.Width, profile.Height, profile.FPS, i)
	}

	args = append(args, "-filter_complex", filterComplex)

	audioFilterComplex := ""
	for i := range profiles {
		if i > 0 {
			audioFilterComplex += "; "
		}
		audioFilterComplex += fmt.Sprintf("[0:a]asplit=%d[a%d]", len(profiles), i)
	}

	if len(profiles) > 1 {
		args = append(args, "-filter_complex", audioFilterComplex)
	}

	for i, profile := range profiles {
		args = append(args,
			fmt.Sprintf("-map", "[v%d]", i),
			"-c:v:"+strconv.Itoa(i), "libx264",
			"-preset:"+strconv.Itoa(i), profile.Preset,
			"-b:v:"+strconv.Itoa(i), profile.VideoBitrate,
			"-maxrate:"+strconv.Itoa(i), profile.VideoBitrate,
			"-bufsize:"+strconv.Itoa(i), profile.VideoBitrate,
			"-g:"+strconv.Itoa(i), strconv.Itoa(profile.FPS*2),
			"-keyint_min:"+strconv.Itoa(i), strconv.Itoa(profile.FPS),
			"-sc_threshold:"+strconv.Itoa(i), "0",
			"-pix_fmt:"+strconv.Itoa(i), "yuv420p",
		)
	}

	for i, profile := range profiles {
		args = append(args,
			fmt.Sprintf("-map", "[a%d]", i),
			"-c:a:"+strconv.Itoa(i), "aac",
			"-b:a:"+strconv.Itoa(i), profile.AudioBitrate,
			"-ar:"+strconv.Itoa(i), "44100",
			"-ac:"+strconv.Itoa(i), "2",
		)
	}

	return args
}
