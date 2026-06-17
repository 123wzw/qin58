package transcode

import (
	"fmt"
	"path/filepath"
	"strconv"
)

type DASHEncoder struct {
	config *DASHConfig
}

func NewDASHEncoder(config *DASHConfig) *DASHEncoder {
	return &DASHEncoder{
		config: config,
	}
}

func (d *DASHEncoder) BuildArgs(streamKey string, profiles []Profile) []string {
	if !d.config.Enabled {
		return nil
	}

	streamDir := filepath.Join(d.config.OutputDir, streamKey)
	mpdPath := filepath.Join(streamDir, "manifest.mpd")

	args := []string{
		"-f", "dash",
		"-seg_duration", fmt.Sprintf("%.3f", d.config.SegmentDuration),
		"-init_seg_name", "init-stream$RepresentationID$.m4s",
		"-media_seg_name", "chunk-stream$RepresentationID$-$Number%05d$.m4s",
		"-window_size", "5",
		"-extra_window_size", "2",
		"-remove_at_exit", "0",
		"-adaptation_sets", "id=0,streams=v id=1,streams=a",
	}

	if d.config.MinBufferTime > 0 {
		args = append(args, "-min_buffer_time", fmt.Sprintf("%.3f", d.config.MinBufferTime))
	}

	args = append(args, mpdPath)

	return args
}

func (d *DASHEncoder) GetMPDPath(streamKey string) string {
	return filepath.Join(d.config.OutputDir, streamKey, "manifest.mpd")
}

func (d *DASHEncoder) GetStreamDir(streamKey string) string {
	return filepath.Join(d.config.OutputDir, streamKey)
}

func BuildDASHVideoEncodeArgs(profiles []Profile) []string {
	var args []string

	filterComplex := ""
	for i, profile := range profiles {
		if i > 0 {
			filterComplex += "; "
		}
		if i == 0 {
			filterComplex += fmt.Sprintf("[0:v]split=%d", len(profiles))
			for j := range profiles {
				filterComplex += fmt.Sprintf("[v%dout]", j)
			}
		}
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
